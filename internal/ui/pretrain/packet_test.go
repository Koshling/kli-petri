package pretrain

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/Koshling/kli-petri/internal/render"
)

func packetFor[T any](t *testing.T, raw string, at int64) (T, *Packet) {
	t.Helper()
	var sample T
	p, err := DecodePacket([]byte(raw), &sample, at)
	if err != nil {
		t.Fatal(err)
	}
	return sample, &p
}

func TestV1ScopeIndependentHistoriesAndPresence(t *testing.T) {
	u := UI{Tab: 1}
	send := func(raw string, at, step int64) {
		s, p := packetFor[ScopeSample](t, raw, at)
		s.Step = &step
		u.ObserveScopePacket(s, p)
	}
	send(`{"training_loss":2,"validation_loss":3,"total_steps":12000,"target_tokens":9007199254740993,"processed_tokens":1,"perplexity":20}`, 10, 0)
	send(`{"training_loss":2}`, 12, 1)
	send(`{"training_loss":0}`, 13, 1)
	send(`{"gradient_norm":0.9,"training_loss":1}`, 11, 1)
	if got := u.scope.series[scopeTrain].points; len(got) != 4 || got[0].value != 2 || got[1].time != 11 ||
		got[2].value != 2 || got[3].value != 0 || got[2].step != got[3].step {
		t.Fatalf("real readings/order lost: %+v", got)
	}
	if u.scope.reading(scopeTrain) != "0" || u.scope.reading(scopeGrad) != "0.9" {
		t.Fatal("wrong per-field freshness")
	}
	send(`{"training_loss":5}`, 13, 1)
	if u.scope.reading(scopeTrain) != "5" {
		t.Fatal("last equal timestamp did not win")
	}
	send(`{"training_loss":null}`, 14, 1)
	send(`{"learning_rate":0.001}`, 20, 2)
	if u.scope.reading(scopeTrain) != "--" || len(u.scope.series[scopeTrain].points) != 5 {
		t.Fatal("null or omission added a sample")
	}
	for i := int64(21); i < 8192; i++ {
		send(`{"training_loss":1.25}`, i, i)
	}
	send(`{"training_loss":1.5}`, 12, 1)
	got := u.scope.series[scopeTrain].points
	if len(got) != scopeHistoryLimit || got[0].time <= 12 || u.scope.reading(scopeTrain) != "1.25" {
		t.Fatal("history bound or old sample handling failed")
	}
	if u.scope.reading(scopeValidation) != "3" || len(u.scope.series[scopeValidation].points) != 1 ||
		u.scope.reading(scopeMetricCount) != "20" || u.scope.counters[0].reading() != "12000" ||
		u.scope.counters[2].reading() != "9007199254740993" {
		t.Fatal("frequent loss samples erased sparse state or rounded an integer")
	}
	if u.scope.bestLoss == nil || *u.scope.bestLoss != 0 {
		t.Fatal("best finite loss did not survive the rolling window")
	}
}

func TestV1TechnicalPerFieldAndSensorMerges(t *testing.T) {
	var u UI
	send := func(raw string, at int64) {
		s, p := packetFor[TechnicalSample](t, raw, at)
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		u.ObserveTechnicalPacket(s, p)
	}
	send(`{"gpu_compute_pct":75,"gpu_energy_wh":9,"system_energy_wh":15,"energy_wh":44,"cpu_pct":50,"training_cpu_pct":35,"training_cpu_comparable":true,
		"fans":[{"device":"GPU","id":"a","name":"Main","rpm":1600,"pct":50},{"device":"CPU","id":"b","rpm":400}],
		"temperatures":[{"device":"GPU","id":"core","celsius":71,"throttle_c":85}]}`, 10)
	tState := &u.Technical
	if !tState.Latest.CPUComparable {
		t.Fatal("same-packet comparable readings not combined")
	}
	send(`{"gpu_compute_pct":75,"fans":[{"device":"GPU","id":"a","pct":0}],"temperatures":[{"device":"GPU","id":"core","celsius":72}]}`, 12)
	send(`{"gpu_compute_pct":90,"gpu_energy_wh":10,"fans":[{"device":"GPU","id":"a","pct":25,"rpm":1700}]}`, 11)
	if *tState.Latest.GPUComputePct != 75 || *tState.Latest.GPUEnergyWh != 10 || *tState.Latest.SystemEnergyWh != 15 || *tState.Latest.EnergyWh != 44 ||
		len(tState.History[0]) != 3 || tState.History[0][1].value != 90 || tState.stats[0].count != 3 ||
		*tState.fans[0].RPM != 1700 || *tState.fans[0].Percent != 0 || *tState.fans[1].RPM != 400 || *tState.temps[0].ThrottleC != 85 {
		t.Fatal("partial hardware updates did not merge independently")
	}
	send(`{"cpu_pct":52,"gpu_compute_pct":null,"gpu_temp_c":null,"fans":[]}`, 13)
	if tState.Latest.CPUComparable || tState.Latest.GPUComputePct != nil || tState.temps[0].Celsius != nil ||
		tState.fans[0].RPM == nil || len(tState.History[0]) != 3 || *tState.Latest.TrainingCPUPct != 35 {
		t.Fatal("null or partial pair had the wrong effect")
	}
	send(`{"cpu_pct":50,"training_cpu_pct":35,"training_cpu_comparable":true}`, 10)
	send(`{"training_cpu_comparable":true}`, 14)
	if tState.Latest.CPUComparable {
		t.Fatal("reused stale or standalone confirmation")
	}
	send(`{"training_cpu_pct":34,"cpu_pct":52,"training_cpu_comparable":true}`, 15)
	send(`{"fans":null,"temperatures":null}`, 16)
	send(`{"fans":[{"device":"GPU","id":"a","rpm":2}],"gpu_temp_c":33}`, 15)
	if !tState.Latest.CPUComparable || tState.fans[0].RPM != nil || tState.fans[0].Name != "Main" ||
		tState.temps[0].Celsius != nil || tState.temps[0].ThrottleC != nil {
		t.Fatal("collection clear lost sensor identity or allowed old readings to return")
	}
	send(`{"gpu_compute_pct":0,"fans":[{"device":"GPU","id":"a","rpm":0}],"gpu_temp_c":0}`, 16)
	if *tState.Latest.GPUComputePct != 0 || *tState.fans[0].RPM != 0 || *tState.temps[0].Celsius != 0 {
		t.Fatal("last equal-time line or zero unavailable")
	}
}

func TestV1SpecialValuesAndFiniteRendering(t *testing.T) {
	u := UI{Tab: 1}
	scope, p := packetFor[ScopeSample](t, `{"training_loss":"NaN","gradient_norm":"+Inf","prediction_entropy":"-Inf","processed_tokens":"NaN","total_steps":100}`, 10)
	step := int64(2)
	scope.Step = &step
	u.ObserveScopePacket(scope, p)
	if !math.IsNaN(*u.scope.series[scopeTrain].current) || !math.IsInf(*scope.GradientNorm, 1) ||
		!math.IsInf(*scope.Entropy, -1) || u.scope.counters[1].reading() != "NaN" || u.scope.bestLoss != nil {
		t.Fatal("exceptional scalar became missing, zero or statistic")
	}
	draw := func(w, h int) string {
		var f render.Frame
		f.Resize(w, h)
		u.Draw(&f)
		return scopeFrameText(&f)
	}
	if screen := draw(160, 50); !strings.Contains(screen, "NaN") || !strings.Contains(screen, "+Inf") || !strings.Contains(screen, "-Inf") {
		t.Fatal("ASCIIloscope does not distinguish all special values")
	}
	tech, p := packetFor[TechnicalSample](t, `{"gpu_compute_pct":"-Inf","core_clock_mhz":"NaN","cpu_cores_pct":[0,"+Inf"],"fans":[{"device":"GPU","id":"fan1","rpm":"+Inf"}],"temperatures":[{"device":"GPU","id":"core","celsius":"NaN","throttle_c":"+Inf"}]}`, 11)
	u.ObserveTechnicalPacket(tech, p)
	u.Tab = 2
	if screen := draw(160, 50); !strings.Contains(screen, "NaN") || !strings.Contains(screen, "-Inf") || u.Animating() || u.Technical.stats[0].count != 0 {
		t.Fatal("nonfinite technical observations affected scales, animation or statistics")
	}
	s, p := packetFor[PetriSample](t, `{"model":"m","layers":2,"focus":{"layer":0,"module":"attention"},"activations":[["NaN",2],["+Inf","-Inf"]],"gradients":[[1,2],[3,4]],"attention":{"head":0,"batch_index":0,"query_positions":[0],"key_positions":[0,1],"weights":[[0.7,"NaN"]]},"top_k":[{"probability":"-Inf"},{"token":"x","probability":0.3}]}`, 12)
	s.Step = &step
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	u.Tab = 0
	u.ObservePetriPacket(s, p, true)
	for _, size := range [][2]int{{80, 24}, {160, 50}, {240, 70}} {
		if screen := draw(size[0], size[1]); !strings.Contains(screen, "peak 2") || !strings.Contains(screen, "? nonfinite") {
			t.Fatalf("matrix at %v: special cells damaged finite peak or were not labeled", size)
		}
	}
	u.Tick(petriSignalPeriod + petriSignalEffect)
	if screen := draw(160, 50); !strings.Contains(screen, "ATTENTION MATRIX") || !strings.Contains(screen, "? nonfinite") {
		t.Fatal("nonfinite attention matrix not drawable")
	}
}

func TestV1PetriDoesNotRewindOrMergeSnapshots(t *testing.T) {
	var u UI
	send := func(at int64, step int64, raw string, historical bool) bool {
		s, p := packetFor[PetriSample](t, raw, at)
		s.Step = &step
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		return u.ObservePetriPacket(s, p, historical)
	}
	send(11, 5, `{"model":"m","layers":4,"focus":{"layer":2,"module":"attention"},"activations":[[2]],"gradients":[[3]]}`, true)
	if send(10, 4, `{"model":"m","layers":4,"focus":{"layer":1,"module":"attention"},"activations":[[4]]}`, false) ||
		u.petri.target != nil || *u.petri.current.Focus.Layer != 2 {
		t.Fatal("late camera snapshot rewound")
	}
	send(11, 5, `{"model":"m","layers":4,"focus":{"layer":2,"module":"attention"},"activations":[[5]]}`, false)
	if len(u.petri.current.Gradients) != 0 || u.petri.current.Activations[0][0] != 5 {
		t.Fatal("equal timestamp did not win atomically")
	}
	send(12, 6, `{"model":"m","layers":4,"focus":{"layer":3,"module":"mlp"}}`, false)
	if *u.petri.latest.Focus.Layer != 3 || *u.petri.current.Focus.Layer != 2 {
		t.Fatal("latest measurement should not wait for the camera")
	}
}

func TestV1OverviewPartialPassportFreshness(t *testing.T) {
	var u UI
	send := func(at int64, raw string) {
		s, p := packetFor[OverviewPassport](t, raw, at)
		if err := s.ValidatePacket(*p); err != nil {
			t.Fatal(err)
		}
		u.ObserveOverviewPacket(s, p)
	}
	send(10, `{"name":"Run","architecture":"A","hardware":"GPU","parameters":99}`)
	send(20, `{"hardware":null,"stage":"live"}`)
	send(15, `{"name":"Renamed","hardware":"old"}`)
	if u.passport.Name != "Renamed" || u.passport.Architecture != "A" || u.passport.Hardware != "" ||
		u.passport.Stage != "live" || *u.passport.Parameters != 99 {
		t.Fatal("passport fields did not merge independently")
	}
}

func TestV1TechnicalRetainedBounds(t *testing.T) {
	var u UI
	for i := range 100 {
		raw := fmt.Sprintf(`{"power_w":100,"fans":[{"device":"GPU","id":"fan%d","rpm":1000}],"temperatures":[{"device":"CPU","id":"temp%d","celsius":40}]}`, i, i)
		s, p := packetFor[TechnicalSample](t, raw, int64(i))
		u.ObserveTechnicalPacket(s, p)
	}
	state := &u.Technical
	if len(state.History[4]) != 24 || state.History[4][0].time != 76 || len(state.fans) != maxTechnicalSensors ||
		len(state.temps) != maxTechnicalSensors || state.stats[2].count != 100 {
		t.Fatal("hardware history, sensor registry or accumulated statistics out of bounds")
	}
}
