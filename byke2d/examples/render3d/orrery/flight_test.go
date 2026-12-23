package main

import "testing"

func TestFlightPath(t *testing.T) {
	path := newFlightPath()

	// the whole dragon has to fit on the coil on the floor
	if path.start < dragonLength {
		t.Errorf("only %.2f m of the coil for a dragon of %.2f m", path.start, float32(dragonLength))
	}

	// the head must not jump, not even when the show repeats
	const step = 0.05
	head := path.at(path.start)
	for phase := float32(0); phase <= showLength; phase += step {
		next := path.at(path.start + path.length()*flightProgress(phase))
		if moved := next.Sub(head).Length(); moved > 4*step {
			t.Errorf("head moved %.2f m at %.2f s", moved, phase)
		}
		head = next
	}
	if gap := head.Sub(path.at(path.start)).Length(); gap > 0.01 {
		t.Errorf("head ends %.2f m away from the start", gap)
	}
}
