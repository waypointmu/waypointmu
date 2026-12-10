// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(wrapDelta(a-b)) < 1e-6 }

// wrapDelta is the difference of two bearings, folded to -180..180.
func wrapDelta(d float64) float64 {
	d = math.Mod(d+540, 360) - 180
	return d
}

func TestCameraQuartersAtRollZero(t *testing.T) {
	own := CamOwn{Bearing: 350, Mark: 0, Roll: 0}
	for _, c := range []struct {
		m       CameraMode
		bearing float64
		mark    float64
	}{{CamForward, 350, 0}, {CamAft, 170, 0}, {CamPort, 80, 0}, {CamStarboard, 260, 0}} {
		v, ok := CameraFor(c.m, own, CamContact{})
		if !ok || !near(v.Bearing, c.bearing) || !near(v.Mark, c.mark) {
			t.Errorf("%s: %+v ok=%v", c.m, v, ok)
		}
	}
}

func TestCameraPitchedAftReversesMark(t *testing.T) {
	own := CamOwn{Bearing: 0, Mark: 40, Roll: 0}
	aft, _ := CameraFor(CamAft, own, CamContact{})
	if !near(aft.Bearing, 180) || !near(aft.Mark, -40) {
		t.Fatalf("aft: bearing %v mark %v, want 180 and -40", aft.Bearing, aft.Mark)
	}
	for _, m := range []CameraMode{CamPort, CamStarboard} {
		v, _ := CameraFor(m, own, CamContact{})
		if !near(v.Mark, 0) {
			t.Errorf("%s with mark 40 has mark %v, want 0", m, v.Mark)
		}
	}
}

func TestCameraRollTiltsTheSides(t *testing.T) {
	v, _ := CameraFor(CamStarboard, CamOwn{Bearing: 0, Roll: 30}, CamContact{})
	if !(v.Mark < -1) {
		t.Fatalf("starboard with a right bank (roll 30) should point down: mark %v", v.Mark)
	}
}

func TestCameraEngineAxes(t *testing.T) {
	// bearing 0 is +X and 90 is +Y: a ship facing 90 has its starboard at bearing 0 (+X)
	v, _ := CameraFor(CamStarboard, CamOwn{Bearing: 90}, CamContact{})
	if !near(v.Bearing, 0) || !near(v.Mark, 0) {
		t.Fatalf("starboard of a ship facing 90: %+v", v)
	}
}

func TestCameraTrackUsesAbsoluteBearing(t *testing.T) {
	v, _ := CameraFor(CamTrack, CamOwn{Bearing: 100, Mark: 30}, CamContact{Bearing: 200, Mark: -15, SizeM: 200})
	if !near(v.Bearing, 200) || !near(v.Mark, -15) {
		t.Fatalf("track %+v", v)
	}
	if !near(v.FrameM, 120) {
		t.Fatalf("frame %v metres, want 120", v.FrameM)
	}
}

func TestCameraFreeAndDefaultFraming(t *testing.T) {
	if _, ok := CameraFor(CamFree, CamOwn{}, CamContact{}); ok {
		t.Fatal("free mode gives a camera")
	}
	v, _ := CameraFor(CamTrack, CamOwn{}, CamContact{Bearing: 10})
	if v.FrameM != 0 {
		t.Fatalf("size 0 frames %v metres, want default 0", v.FrameM)
	}
	f, _ := CameraFor(CamFollow, CamOwn{}, CamContact{SizeM: 200})
	if f.FrameM <= 120 {
		t.Fatalf("follow %v metres, want wider than track", f.FrameM)
	}
}

func TestParseCameraMode(t *testing.T) {
	if _, err := ParseCameraMode("track"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseCameraMode("orbit"); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

func TestCameraFromFeedIsDirect(t *testing.T) {
	v := FromFeed(-30, 12, 90)
	if !near(v.Bearing, 330) || v.Mark != 12 || v.FovH != 90 {
		t.Fatalf("feed %+v", v)
	}
}

func TestVerticalFov(t *testing.T) {
	if got := VerticalFov(90, 800, 600); math.Abs(got-73.74) > 0.01 {
		t.Fatalf("90 horizontal on 4:3 gives %v vertical, want 73.74", got)
	}
	if got := VerticalFov(90, 600, 600); math.Abs(got-90) > 1e-9 {
		t.Fatalf("square picture: %v", got)
	}
	if VerticalFov(0, 800, 600) != 0 {
		t.Fatal("no field gives a field")
	}
}
