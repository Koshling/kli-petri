package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Koshling/kli-petri/internal/render"
	"github.com/Koshling/kli-petri/internal/ui/pretrain"
)

func TestAdaptiveTechnicalExamples(t *testing.T) {
	for _, name := range []string{"minimal", "expanded"} {
		t.Run(name, func(t *testing.T) {
			var samples []*pretrain.TechnicalSample
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			events := make(chan Event)
			go ReadSource(ctx, filepath.Join("..", "..", "examples", "technical-"+name+"-synthetic.jsonl"), events)
			for e := range events {
				if e.Lifecycle != nil {
					continue
				}
				if e.Err != nil || e.Technical == nil || e.Technical.Status != "SYNTHETIC" {
					t.Fatalf("invalid synthetic record: %+v", e)
				}
				samples = append(samples, e.Technical)
			}
			if len(samples) == 0 {
				t.Fatal("empty example")
			}
			if name == "minimal" {
				s := samples[0]
				if len(samples) != 1 || s.GPUComputePct == nil || *s.GPUComputePct != 0 ||
					s.CPUTempC == nil || s.CPUPercent != nil || len(s.Fans) != 0 {
					t.Fatal("minimal example must distinguish a real zero from an absent field")
				}
				return
			}
			s := samples[0]
			if len(samples) < 3 || len(s.Fans) < 4 || len(s.Temperatures) < 4 ||
				s.SystemEnergyWh == nil || s.GPUEnergyWh == nil || s.PCIeRXMBps == nil ||
				!s.CPUComparable || !s.RAMComparable || !s.VRAMComparable {
				t.Fatal("expanded record missing expected hardware readings")
			}
			gap := samples[1]
			if gap.PCIeTXMBps != nil || gap.TrainingRAMGB != nil || gap.Temperatures[0].Celsius != nil {
				t.Fatal("missing readings must stay nil")
			}
			ui := pretrain.UI{Tab: 4}
			ui.Observe(*s)
			var f render.Frame
			f.Resize(160, 50)
			ui.Draw(&f)
			var text strings.Builder
			for _, c := range f.Cells {
				text.WriteRune(c.Rune)
			}
			for _, want := range []string{"GPU energy 58 Wh", "System energy 92 Wh", "GPU Hotspot 79 C"} {
				if !strings.Contains(text.String(), want) {
					t.Errorf("Overview missing %q", want)
				}
			}
		})
	}
}

func TestTechnicalSensorLimits(t *testing.T) {
	var sensors []string
	for i := 0; i < 25; i++ {
		sensors = append(sensors, fmt.Sprintf(`{"id":"%d","device":"GPU"}`, i))
	}
	for _, fields := range []string{
		`"fans":[` + strings.Join(sensors, ",") + `]`,
		`"temperatures":[{"id":"gpu","device":"GPU"},{"id":"gpu","device":"GPU"}]`,
		`"fans":[{"id":"gpu"}]`,
	} {
		if _, err := decodeRecord([]byte(`{"type":"technical","technical":{` + fields + `}}`)); err == nil {
			t.Errorf("invalid collection passed: %s", fields)
		}
	}
}

func TestReadSource(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		errors     bool
		count      int
	}{
		{"ok.json", `{"a":1}`, false, 0},
		{"ok.jsonl", "{\"a\":1}\n{\"x\":null}\n", false, 0},
		{"bad.jsonl", "{\"a\":1}\n{bad}\n", true, 0},
		{"bad.json", "[]", true, 0},
	} {
		path := filepath.Join(t.TempDir(), tc.name)
		if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		ch := make(chan Event)
		go ReadSource(context.Background(), path, ch)
		count, failed := 0, false
		for e := range ch {
			if e.Data {
				count++
			}
			if e.Err != nil || e.Warning != nil {
				failed = true
			}
		}
		if count != tc.count || failed != tc.errors {
			t.Fatalf("%s: count=%d error=%v", tc.name, count, failed)
		}
	}
}

func TestTechnicalRecord(t *testing.T) {
	e, err := decodeRecord([]byte(`{"type":"technical","technical":{"gpu_temp_c":63,"fan_rpm":1500,"unknown":42}}`))
	if err != nil || e.Technical == nil || e.Technical.GPUTempC == nil || *e.Technical.GPUTempC != 63 {
		t.Fatalf("technical decode: %+v, %v", e, err)
	}
	if e.Technical.PowerW != nil {
		t.Fatal("missing power became a value")
	}
	if _, err := decodeRecord([]byte(`{"type":"technical","technical":{"fan_rpm":"fast"}}`)); err == nil {
		t.Fatal("malformed field accepted")
	}
}

func TestScopeSource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan Event)
	go ReadSource(ctx, filepath.Join("..", "..", "examples", "asciiloscope-synthetic.jsonl"), events)
	train, val := 0, 0
	for e := range events {
		if e.Lifecycle != nil {
			continue
		}
		if e.Err != nil || e.Warning != nil {
			t.Fatal(e.Err)
		}
		s := e.Scope
		if s == nil || s.Step == nil || !s.Synthetic {
			t.Fatal("sample missing typed payload, step, or synthetic label")
		}
		if s.TrainingLoss != nil {
			train++
		}
		if s.ValidationLoss != nil {
			val++
		}
	}
	if train == 0 || val == 0 || val >= train {
		t.Fatalf("unexpected demo sample counts: training %d, validation %d", train, val)
	}
	if _, err := decodeRecord([]byte(`{"type":"asciiloscope","asciiloscope":{"training_loss":1}}`)); err == nil {
		t.Fatal("scope sample without a step was accepted")
	}
}

func TestTextWallRecord(t *testing.T) {
	e, err := decodeRecord([]byte(`{"type":"text_wall","text_wall":{"step":0,"kind":"variable","prompt":"Start","continuation":"","source":"validation"}}`))
	if err != nil || e.TextWall == nil || e.TextWall.Continuation == nil || e.TextWall.Source != "validation" {
		t.Fatalf("text wall record: %+v, %v", e, err)
	}
	if _, err := decodeRecord([]byte(`{"type":"text_wall","text_wall":{"step":0,"kind":"fixed","prompt":"Start"}}`)); err == nil {
		t.Fatal("missing continuation was accepted")
	}
}

func TestPetriSource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan Event)
	go ReadSource(ctx, filepath.Join("..", "..", "examples", "petri-synthetic.jsonl"), events)
	count := 0
	for e := range events {
		if e.Lifecycle != nil {
			continue
		}
		if e.Err != nil || e.Warning != nil {
			t.Fatal(e.Err)
		}
		if e.Petri == nil || !e.Petri.Synthetic || len(e.Petri.Activations) == 0 ||
			len(e.Petri.Gradients) == 0 || len(e.Petri.TopK) == 0 {
			t.Fatal("demo record missing a required review signal")
		}
		count++
	}
	if count < 2 {
		t.Fatal("demo requires multiple snapshots")
	}
	raw := `{"type":"petri","petri":{"model":"demo","layers":2,"step":0,"focus":{"layer":0,"module":"attention"}`
	for _, tail := range []string{`,"activations":[[1,2],[3]]}}`, `,"top_k":[{"token":"x","probability":1.1}]}}`} {
		if _, err := decodeRecord([]byte(raw + tail)); err == nil {
			t.Fatal("invalid Petri measurement was accepted")
		}
	}
	if e, err := decodeRecord([]byte(raw + "}}")); err != nil || e.Petri == nil {
		t.Fatalf("snapshot without optional signals: %v", err)
	}
}

func TestOverviewMixedDemo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan Event)
	go ReadSource(ctx, filepath.Join("..", "..", "examples", "overview-synthetic.jsonl"), events)
	var passport, petri, loss, validation, energy, text bool
	ui := pretrain.UI{Tab: 4}
	for e := range events {
		if e.Lifecycle != nil {
			continue
		}
		if e.Err != nil || e.Warning != nil {
			t.Fatal(e.Err)
		}
		passport = passport || (e.Overview != nil && e.Overview.Synthetic)
		petri = petri || e.Petri != nil
		loss = loss || (e.Scope != nil && e.Scope.TrainingLoss != nil && e.Scope.Tokens != nil)
		validation = validation || (e.Scope != nil && e.Scope.ValidationLoss != nil)
		energy = energy || (e.Technical != nil && e.Technical.GPUEnergyWh != nil)
		text = text || (e.TextWall != nil && e.TextWall.Kind == "fixed")
		switch {
		case e.Overview != nil:
			ui.ObserveOverviewPacket(*e.Overview, e.Packet)
		case e.Petri != nil:
			ui.ObservePetriPacket(*e.Petri, e.Packet, e.Historical)
		case e.Scope != nil:
			ui.ObserveScopePacket(*e.Scope, e.Packet)
		case e.Technical != nil:
			ui.ObserveTechnicalPacket(*e.Technical, e.Packet)
		case e.TextWall != nil:
			ui.ObserveTextWallPacket(*e.TextWall, e.Packet)
		}
	}
	if !(passport && petri && loss && validation && energy && text) {
		t.Fatal("demo is missing one or more Overview signals")
	}
	var f render.Frame
	f.Resize(160, 50)
	ui.Draw(&f)
	var screen strings.Builder
	for _, c := range f.Cells {
		screen.WriteRune(c.Rune)
	}
	for _, want := range []string{"124,000,000 PARAMETERS", "Tokens 20,120,000 / 20,480,000", "Layer L08", "GPU energy 58 Wh", "Step 100", "Step 3400"} {
		if !strings.Contains(screen.String(), want) {
			t.Errorf("rendered demo missing %q", want)
		}
	}
}
