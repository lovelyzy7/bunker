#!/usr/bin/env bash
set -euo pipefail
root_dir="$(cd "$(dirname "$0")/../.." && pwd)"
sdk_dir="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
ndk_dir="${ANDROID_NDK_HOME:-$sdk_dir/ndk/27.2.12479018}"
case "$(uname -s)" in Darwin) host_tag=darwin-x86_64;; Linux) host_tag=linux-x86_64;; MINGW*|MSYS*|CYGWIN*) host_tag=windows-x86_64;; *) echo "Use macOS, Linux or Windows (git bash) to build the native library" >&2; exit 1;; esac
export CC="$ndk_dir/toolchains/llvm/prebuilt/$host_tag/bin/aarch64-linux-android26-clang"
version="$(python3 "$root_dir/scripts/version.py")"
export GOOS=android GOARCH=arm64 CGO_ENABLED=1
cd "$root_dir/server"
test -f gen/proto/user.pb.go || { echo "Generate protobuf first: cd server && make proto" >&2; exit 1; }
mkdir -p ../android/app/src/main/jniLibs/arm64-v8a
# Bunker's version for the launcher APK (build_info.py reads it into build.json).
mkdir -p ../android/app/src/main/assets/lunar
printf '%s\n' "$version" > ../android/app/src/main/assets/lunar/bunker-version.txt
python3 "$root_dir/android/tools/build_info.py" > ../android/app/src/main/assets/lunar/game-patch.txt
# The Bunker emblem for the notification and the launcher shortcut (Look.java; drawn by bunker_icon.py).
cp ../android/emblem/bunker-emblem-notification.png ../android/emblem/bunker-emblem-shortcut.png ../android/app/src/main/assets/lunar/
# Licences of the upscaling shaders (render_scale_shaders.h), shipped with them.
mkdir -p ../android/app/src/main/assets/lunar/licenses
cp ../android/licenses/*.txt ../android/app/src/main/assets/lunar/licenses/
# Lunar Tear's licence, from its own repository: the repository's LICENSE is Bunker's.
cp "$root_dir/upstream/lunar-tear/LICENSE" ../android/app/src/main/assets/lunar/LUNAR_TEAR_LICENSE.txt
# The launcher rebuilds itself for an update (bunker_update.py) with the same
# tools and public signing key as the web builder.
rm -rf ../android/app/src/main/python/bunker_tools && mkdir -p ../android/app/src/main/python/bunker_tools ../android/app/src/main/assets/lunar/signing
cp ../android/tools/apk_sign.py ../android/tools/assemble_apk.py ../android/tools/axml.py ../android/tools/build_info.py ../android/tools/notice_pack.py ../android/tools/game_patch.py \
   ../android/tools/region.py ../android/tools/command.py ../android/app/src/main/python/bunker_tools/
cp ../android/tools/privacy.py ../android/tools/telemetry_patches.json ../android/tools/telemetry_patches_jp.json ../android/app/src/main/python/bunker_tools/
: > ../android/app/src/main/python/bunker_tools/__init__.py
cp ../web/signing/bunker-key.pem ../web/signing/bunker-cert.der ../android/app/src/main/assets/lunar/signing/
go build -buildmode=c-shared -trimpath -ldflags="-s -w -X lunar-tear/server/internal/bunkerversion.Version=$version -extldflags=-Wl,-z,max-page-size=16384,-z,common-page-size=16384" \
  -o ../android/app/src/main/jniLibs/arm64-v8a/liblunar.so ./cmd/android-bridge
# Frame rate and resolution choices, applied in the game's process (DisplayPatch.java).
"$CC" -shared -fPIC -O2 -Wall -Wextra -Werror -s -Wl,-z,max-page-size=16384,-z,common-page-size=16384 \
  -o ../android/app/src/main/jniLibs/arm64-v8a/libbunkerdisplay.so ../android/app/src/main/cpp/display_patch.c ../android/app/src/main/cpp/roulette_ads.c ../android/app/src/main/cpp/bunker_button.c ../android/app/src/main/cpp/controller_actions.c ../android/app/src/main/cpp/title_now.c ../android/app/src/main/cpp/bunker_button_layout.c ../android/app/src/main/cpp/big_hunt_season.c ../android/app/src/main/cpp/arena_season.c ../android/app/src/main/cpp/flying_mom.c ../android/app/src/main/cpp/render_pace.c ../android/app/src/main/cpp/badge_pace.c ../android/app/src/main/cpp/render_effects.c ../android/app/src/main/cpp/render_scale.c ../android/app/src/main/cpp/text_buffer.c ../android/app/src/main/cpp/remain_days.c\
  ../android/app/src/main/cpp/gimmick_capacity.c ../android/app/src/main/cpp/guerrilla_unlock.c ../android/app/src/main/cpp/camera_edge.c ../android/app/src/main/cpp/egl_sync.c ../android/app/src/main/cpp/audio_resume.c -llog -lGLESv3 -lEGL
