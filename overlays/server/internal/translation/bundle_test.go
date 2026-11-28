package translation

import (
	"bytes"
	"math/rand"
	"testing"

	"lunar-tear/server/mobile/unityasset"
)

func TestMaskUnmaskRoundTrip(t *testing.T) {
	plain := make([]byte, 1000)
	rand.New(rand.NewSource(1)).Read(plain)
	copy(plain, "UnityFS")
	plain[0] = 'U'
	for _, marker := range []byte{0x31, 0x32} {
		masked := Mask(plain, "text)en)ui", marker)
		if masked[0] != marker {
			t.Fatalf("marker %x: first byte %x", marker, masked[0])
		}
		back, err := unityasset.Unmask(masked, "text)en)ui")
		if err != nil || !bytes.Equal(back, plain) {
			t.Fatalf("marker %x: round trip failed (%v)", marker, err)
		}
	}
}
