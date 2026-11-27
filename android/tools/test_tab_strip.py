#!/usr/bin/env python3
"""The nav strips keep their scroll place from page to page (fork's port of
upstream 1.12.8's tab-strip fix): phones scroll a strip sideways, and a strip
that reopened at its first chip pushed the open chip out of view. Each strip
saves its scrollLeft (sessionStorage) and restores it, with the open chip
scrolled into view.

Deck Builder reloads itself once its pieces are ready; a tab tapped while they
were prepared waited on the server and the reload cancelled it. The reload now
backs off when the player has left (beforeunload / off-site click).

Pages are rendered from overlays/python/web/templates with stand-in answers.
Needs playwright and jinja2 and a browser; skipped without them.
"""
from http.server import HTTPServer, SimpleHTTPRequestHandler
from pathlib import Path
import threading, unittest

ROOT = Path(__file__).resolve().parents[2]
TEMPLATES = ROOT / "overlays/python/web/templates"
STATIC = ROOT / "overlays/python/web/static"
FIXTURES = ROOT / "android/tools/fixtures/tab_strip"

try:
    from jinja2 import DictLoader, Environment, FileSystemLoader, ChoiceLoader
    from playwright.sync_api import Error as PlaywrightError, sync_playwright
except ImportError:  # pragma: no cover - the browser tests are optional
    sync_playwright = None


class Handler(SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=str(FIXTURES), **kwargs)

    def translate_path(self, path):
        path = path.split("?", 1)[0].split("#", 1)[0]
        if path.startswith("/static/"):
            return str(STATIC / path[len("/static/"):])
        return super().translate_path(path)

    def log_message(self, *a):
        pass


def render_pages():
    env = Environment(loader=ChoiceLoader([
        DictLoader({"plain.html": '{% extends "base.html" %}{% block content %}<h1 id="page">{{ active }}</h1>{% endblock %}'}),
        FileSystemLoader(str(TEMPLATES))]))

    class State:
        static_version = "test"
        pod_extras = True
        current_user_id = None

    class Request:
        state = State()
        cookies = {}

    def plain(active):
        return env.get_template("plain.html").render(request=Request(), active=active)

    FIXTURES.mkdir(parents=True, exist_ok=True)
    (FIXTURES / "a.html").write_text(plain("calendar"), encoding="utf-8")
    (FIXTURES / "b.html").write_text(plain("gift"), encoding="utf-8")


@unittest.skipIf(sync_playwright is None, "needs playwright and jinja2 and a browser")
class TabStrip(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        render_pages()
        cls.httpd = HTTPServer(("127.0.0.1", 0), Handler)
        cls.port = cls.httpd.server_address[1]
        threading.Thread(target=cls.httpd.serve_forever, daemon=True).start()
        cls.playwright = sync_playwright().start()
        cls.browser = None
        for options in ({}, {"channel": "chrome"},
                        {"executable_path": r"C:/Program Files/Google/Chrome/Application/chrome.exe"},
                        {"executable_path": r"C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe"}):
            try:
                cls.browser = cls.playwright.chromium.launch(headless=True, **options)
                break
            except PlaywrightError:
                continue
        if cls.browser is None:
            cls.playwright.stop()
            raise unittest.SkipTest("no browser: python -m playwright install chromium")
        cls.page = cls.browser.new_page(viewport={"width": 560, "height": 800})
        cls.page_a_html = (FIXTURES / "a.html").read_text(encoding="utf-8")

    @classmethod
    def tearDownClass(cls):
        cls.browser.close()
        cls.playwright.stop()
        cls.httpd.shutdown()

    def base(self):
        return f"http://127.0.0.1:{self.port}/"

    def open_strip(self):
        self.page.click('.nav-strip-btn[data-strip="tools"]')
        self.page.wait_for_selector('.nav-strip[data-strip="tools"]', state="visible")

    def test_strip_keeps_its_scroll_place(self):
        self.page.goto(self.base() + "a.html")
        self.open_strip()
        strip = self.page.locator('.nav-strip[data-strip="tools"]')
        # Scroll mid-strip, let scroll-snap settle, and remember where it landed.
        at = strip.evaluate("el => { el.scrollLeft = 300; el.dispatchEvent(new Event('scroll')); return el.scrollLeft; }")
        self.assertGreater(at, 0)
        self.page.goto(self.base() + "b.html")
        self.open_strip()
        back = self.page.locator('.nav-strip[data-strip="tools"]').evaluate("el => el.scrollLeft")
        self.assertEqual(back, at)

    def test_open_chip_is_scrolled_into_view(self):
        self.page.goto(self.base() + "a.html")
        self.open_strip()
        # Tap a mid-strip chip; the server side is stubbed out, so the tap
        # reloads the same page (chips are plain links).
        self.page.route("**/patcher/**", lambda route: route.fulfill(
            status=200, content_type="text/html", body=self.page_a_html))
        self.page.click('.nav-strip[data-strip="tools"] a.chip[data-i18n="nav.calendar"]')
        self.page.wait_for_load_state()
        self.open_strip()
        box = self.page.locator('.nav-strip[data-strip="tools"] a.on').bounding_box()
        strip_box = self.page.locator('.nav-strip[data-strip="tools"]').bounding_box()
        self.assertIsNotNone(box)
        self.assertGreaterEqual(box["x"], strip_box["x"] - 1)
        self.assertLessEqual(box["x"] + box["width"], strip_box["x"] + strip_box["width"] + 1)

    def test_deck_builder_reload_backs_off_when_leaving(self):
        text = (ROOT / "overlays/python/web/templates/deck_builder.html").read_text(encoding="utf-8")
        self.assertIn("beforeunload", text)
        self.assertIn("if (PREPARING) prepare(null).then(ok => { if (ok && !leaving) location.reload(); });", text)


if __name__ == "__main__":
    unittest.main()
