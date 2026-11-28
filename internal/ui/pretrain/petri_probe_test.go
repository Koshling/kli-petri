package pretrain

import (
	"strings"
	"testing"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

func TestNextProbeInterleavedUpdatesAndTabs(t *testing.T) {
	zero := time.Unix(100, 0)
	u := UI{}
	draw := func(at time.Time, w, h int) string {
		var f render.Frame
		f.Resize(w, h)
		u.DrawAt(&f, at)
		return scopeFrameText(&f)
	}
	if got := draw(zero, 160, 50); !strings.Contains(got, "NEXT PROBE WAITING") || u.Animating() {
		t.Fatal("missing schedule must wait without an animation")
	}
	deadline := int64(6000)
	sample := petriTestSample(1, "attention", 1)
	sample.NextFocusT = &deadline
	p := Packet{Time: 1000, Fields: Fields{"next_focus_t": nil}}
	if !u.ObservePetriPacketAt(sample, &p, false, zero) {
		t.Fatal("initial snapshot rejected")
	}
	if got := draw(zero, 160, 50); !strings.Contains(got, "0% | 5.0s") {
		t.Fatal("probe did not start at zero")
	}
	half := zero.Add(2500 * time.Millisecond)
	if got := draw(half, 160, 50); !strings.Contains(got, "50% | 2.5s") {
		t.Fatal("incorrect intermediate probe")
	}
	status := u.ClockStatus(half, 160, 50)
	u.Key('5')
	if got := draw(half, 160, 50); !strings.Contains(got, "50% | 2.5s") || !strings.Contains(got, "NEXT PROBE") {
		t.Fatal("Overview disagrees with Petri at the same moment")
	}
	if got := draw(half, 80, 24); !strings.Contains(got, "PROBE [") || !strings.Contains(got, "50%") {
		t.Fatal("compact probe missing")
	}
	u.Key('1')
	if u.ClockStatus(half, 160, 50) != status {
		t.Fatal("tab switch restarted the clock")
	}
	refresh := petriTestSample(1, "attention", 2)
	if !u.ObservePetriPacketAt(refresh, &Packet{Time: 2800}, false, half) {
		t.Fatal("same-focus refresh was rejected")
	}
	if u.ClockStatus(half, 160, 50) != status {
		t.Fatal("same-focus refresh or local anchor moved progress backwards")
	}
	if u.ObservePetriPacketAt(petriTestSample(3, "norm", 0), &Packet{Time: 1300}, false, half) {
		t.Fatal("late snapshot moved the camera or progress")
	}
	if u.ClockStatus(half, 160, 50) != status {
		t.Fatal("late snapshot changed countdown")
	}
	deadline = 8500
	replan := petriTestSample(1, "attention", 3)
	replan.NextFocusT = &deadline
	p.Time = 3500
	u.ObservePetriPacketAt(replan, &p, false, half)
	if state := u.petri.probe.display(half, 160); state.percent != 33 || state.tenths != 50 {
		t.Fatalf("same-focus replan lost interval start: %+v", state)
	}
	inFuture := half.Add(10 * time.Second)
	if got := draw(inFuture, 160, 50); !strings.Contains(got, "100% WAITING") {
		t.Fatal("deadline should wait at 100 percent")
	}
	if u.Animating() || u.petri.target != nil || u.ClockStatus(inFuture, 160, 50) != u.ClockStatus(inFuture.Add(time.Hour), 160, 50) {
		t.Fatal("completed countdown created animation or started a flight")
	}
	next := petriTestSample(7, "mlp", 4)
	u.ObservePetriPacketAt(next, &Packet{Time: 9000}, false, inFuture)
	if u.petri.target == nil || !u.petri.full || u.petri.probe.display(inFuture, 160).state != probeUnknown {
		t.Fatal("a real focus did not trigger the existing full flight or kept the old schedule")
	}
}

func TestNextProbeLifecycleAndRestoration(t *testing.T) {
	now := time.Unix(200, 0)
	u := UI{Tab: 4}
	u.SetRunState(RunState{Kind: "start", RunID: "r"})
	deadline := int64(6000)
	s := petriTestSample(1, "attention", 1)
	s.NextFocusT = &deadline
	p := Packet{Time: 1000, Fields: Fields{"next_focus_t": nil}}
	u.ObservePetriPacketAt(s, &p, true, now)
	if u.petri.probe.display(now, 160).state != probeUnknown || u.Animating() {
		t.Fatal("historical plan started a countdown")
	}
	p.Time = 2000
	u.ObservePetriPacketAt(s, &p, false, now)
	if u.petri.probe.display(now, 160).percent != 20 {
		t.Fatal("live declaration did not use restored focus interval")
	}
	u.SetRunState(RunState{Kind: "end", RunID: "r", Time: 3000, Status: "stopped"})
	p.Time = 3000
	u.ObservePetriPacketAt(s, &p, false, now)
	if u.petri.probe.display(now, 160).state != probeUnknown {
		t.Fatal("end allowed late plans")
	}
	u.SetRunState(RunState{Kind: "resume", RunID: "r", Time: 4000})
	p.Time = 3500
	u.ObservePetriPacketAt(s, &p, false, now)
	if u.petri.probe.display(now, 160).state != probeUnknown {
		t.Fatal("pre-resume measurement restored an old deadline")
	}
	p.Time = 4100
	u.ObservePetriPacketAt(s, &p, false, now)
	if v := u.petri.probe.display(now, 160); v.state != probeCounting || v.percent != 0 {
		t.Fatal("new post-resume schedule did not start")
	}
	cancel := petriTestSample(1, "attention", 2)
	p.Time = 4200
	u.ObservePetriPacketAt(cancel, &p, false, now)
	if u.petri.probe.display(now, 160).state != probeUnknown {
		t.Fatal("explicit null failed to clear the schedule")
	}
}

func TestSourceAgeAndStickySyntheticMarker(t *testing.T) {
	zero := time.Unix(999, 0)
	ui := UI{Tab: 2, Source: "stream.jsonl", SourceState: "FOLLOW", SourceErrors: 2, LastSourceData: zero}
	ui.Observe(TechnicalSample{Status: "SYNTHETIC"})
	ui.Observe(TechnicalSample{Status: "online"})
	ui.ObserveOverview(OverviewPassport{Name: "synthetic", Synthetic: true})
	ui.ObserveOverview(OverviewPassport{Name: "later"})
	var f render.Frame
	f.Resize(160, 50)
	ui.DrawAt(&f, zero.Add(6*time.Second))
	result := scopeFrameText(&f)
	for _, want := range []string{"FOLLOW", "age 6s", "ERR 2", "Technical [SYNTHETIC DATA]"} {
		if !strings.Contains(result, want) {
			t.Errorf("missing %q", want)
		}
	}
	if ui.ClockStatus(zero.Add(60*time.Second), 160, 50) != ui.ClockStatus(zero.Add(61*time.Second), 160, 50) {
		t.Fatal("old source age should refresh at minute granularity")
	}
	ui.Key('5')
	f.Resize(160, 50)
	ui.DrawAt(&f, zero)
	if !strings.Contains(scopeFrameText(&f), "Overview [SYNTHETIC DATA]") {
		t.Fatal("Overview lost the synthetic marker")
	}
}
