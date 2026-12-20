package media

import (
	"math"
	"os"
	"testing"
)

func TestContainers(t *testing.T) {
	for _, ext := range []string{"mp4", "webm", "mkv", "avi"} {
		t.Run(ext, func(t *testing.T) {
			f, e := os.Open("testdata/test." + ext)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			v, e := Probe(f)
			if e != nil || v.Width != 90 || v.Height != 160 || math.Abs(v.Seconds-.3) > .01 || v.Codec == "" {
				t.Fatalf("%+v %v", v, e)
			}
		})
	}
}
func TestInvalid(t *testing.T) {
	f, e := os.CreateTemp(t.TempDir(), "*.mp4")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if _, e = Probe(f); e == nil {
		t.Fatal("accepted empty file")
	}
}
