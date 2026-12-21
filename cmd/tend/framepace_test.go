package main

import "testing"

// TestTheClientSlowsDownOnlyWhenNothingIsDrawn: idle, the client wakes four
// times a second instead of sixty. If it slowed down while something was
// being drawn, output and typing would come in a quarter of a second late;
// if it never slowed down, a still session would keep spending a core's few
// per cent and the battery's wakeups for nothing.
func TestTheClientSlowsDownOnlyWhenNothingIsDrawn(t *testing.T) {
	var p framePace
	for i := 0; i < idleFrames*3; i++ {
		if _, ok := p.frame(true); ok {
			t.Fatal("frames that draw must keep the fast pace")
		}
	}
	for i := 1; i < idleFrames; i++ {
		if _, ok := p.frame(false); ok {
			t.Fatalf("slowed after %d quiet frames, before %d", i, idleFrames)
		}
	}
	if d, ok := p.frame(false); !ok || d != idleFrameInterval {
		t.Fatalf("after %d quiet frames the pace must be %v, got %v %v", idleFrames, idleFrameInterval, d, ok)
	}
	if _, ok := p.frame(false); ok {
		t.Error("an idle loop must not reset its ticker every frame")
	}
	if d, ok := p.busy(); !ok || d != frameInterval {
		t.Errorf("something happening must bring the fast pace back, got %v %v", d, ok)
	}
	for i := 1; i < idleFrames; i++ {
		p.frame(false)
	}
	if _, ok := p.frame(true); ok {
		t.Error("a frame drawn while still fast changes nothing")
	}
	if p.quiet != 0 {
		t.Error("a frame drawn must start the quiet count again")
	}
}
