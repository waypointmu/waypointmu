// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import "testing"

func TestCameraModes(t *testing.T) {
	own := CamOwn{Bearing: 350, Mark: 5, Roll: 2}
	tg := CamContact{Rel: 30, Mark: -10, DistanceM: 4000, SizeM: 200}
	cases := []struct {
		m       CameraMode
		bearing float64
		mark    float64
	}{
		{CamForward, 350, 5}, {CamAft, 170, 5}, {CamPort, 260, 5}, {CamStarboard, 80, 5},
		{CamTrack, 20, -10}, {CamFollow, 20, -10},
	}
	for _, c := range cases {
		v, ok := CameraFor(c.m, own, tg)
		if !ok || v.Bearing != c.bearing || v.Mark != c.mark || v.Roll != 2 {
			t.Errorf("%s: %+v ok=%v", c.m, v, ok)
		}
	}
}

func TestCameraFreeKeepsOrbit(t *testing.T) {
	if _, ok := CameraFor(CamFree, CamOwn{}, CamContact{}); ok {
		t.Fatal("free mode gives a camera")
	}
}

func TestCameraFramesTheContact(t *testing.T) {
	near, _ := CameraFor(CamTrack, CamOwn{}, CamContact{SizeM: 200})
	far, _ := CameraFor(CamFollow, CamOwn{}, CamContact{SizeM: 200, DistanceM: 9000})
	if near.Extent <= 0 || far.Extent < near.Extent {
		t.Fatalf("extents %v and %v", near.Extent, far.Extent)
	}
	if v, _ := CameraFor(CamForward, CamOwn{}, CamContact{}); v.Extent != 0 {
		t.Fatal("forward asks for framing")
	}
}

func TestCameraBearingWraps(t *testing.T) {
	v, _ := CameraFor(CamStarboard, CamOwn{Bearing: 300}, CamContact{})
	if v.Bearing != 30 {
		t.Fatalf("bearing %v", v.Bearing)
	}
	v, _ = CameraFor(CamPort, CamOwn{Bearing: 10}, CamContact{})
	if v.Bearing != 280 {
		t.Fatalf("bearing %v", v.Bearing)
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
