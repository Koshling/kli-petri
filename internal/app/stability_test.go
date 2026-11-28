package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
	"github.com/Koshling/kli-petri/internal/ui/pretrain"
)

func TestV1FixedPromptUsesOriginalText(t *testing.T) {
	for _, pair := range [][2]string{
		{"Station a—b", "Station a–b"},
		{strings.Repeat("a", 2048) + "x", strings.Repeat("a", 2048) + "y"},
		{"station\r\nwait", "station\nwait"},
		{"pinned", ""},
	} {
		var d journalDecoder
		mustDecodeV1(t, &d, v1Start)
		payload := func(prompt string) json.RawMessage {
			b, _ := json.Marshal(prompt)
			return json.RawMessage(fmt.Sprintf(`{"kind":"fixed","prompt":%s,"continuation":"sample"}`, b))
		}
		record := func(prompt string) []byte {
			return []byte(fmt.Sprintf(`{"type":"text_wall","t":100,"step":1,"data":%s}`, payload(prompt)))
		}
		first, err := d.decode(record(pair[0]))
		if err != nil {
			t.Fatal(err)
		}
		var ui pretrain.UI
		if !ui.ObserveTextWallPacket(*first.TextWall, first.Packet) {
			t.Fatal("UI rejected original prompt")
		}
		if _, err := d.decode(record(pair[1])); err == nil {
			t.Fatal("distinct raw prompt accepted")
		}
		at, step := int64(110), int64(2)
		wire := envelopeV1{Type: "text_wall", Time: &at, Step: &step, Data: payload(pair[1])}
		rejected, err := decodeV1(wire)
		if err != nil || ui.ObserveTextWallPacket(*rejected.TextWall, rejected.Packet) {
			t.Fatalf("UI prompt check: %v", err)
		}
		mustDecodeV1(t, &d, string(record(pair[0])))
		for _, fields := range []string{"", `"prompt":null,`} {
			mustDecodeV1(t, &d, `{"type":"text_wall","t":200,"step":2,"data":{"kind":"fixed",`+fields+`"continuation":"sample"}}`)
		}
	}
}

func TestV1HardwareRangesAndExceptionalValues(t *testing.T) {
	var d journalDecoder
	mustDecodeV1(t, &d, v1Start)
	for _, field := range []string{
		`"gpu_compute_pct":100.1`, `"cpu_pct":-1`, `"training_cpu_pct":101`, `"memory_controller_pct":-0.01`,
		`"cpu_cores_pct":[0,101]`, `"fan_rpm":-1`, `"fan_pct":101`, `"fan2_pct":-1`,
		`"fans":[{"device":"GPU","id":"a","rpm":-1}]`, `"fans":[{"device":"GPU","id":"a","pct":-1}]`,
		`"fans":[{"device":"GPU","id":"a","target_pct":101}]`,
		`"ram_total_gb":0`, `"vram_total_gb":0`, `"shared_gpu_total_gb":-1`, `"ram_used_gb":-1`,
		`"training_ram_gb":-1`, `"training_vram_gb":-1`, `"vram_used_gb":-1`, `"shared_gpu_used_gb":-1`,
		`"pcie_rx_mb_s":-1`, `"pcie_tx_mb_s":-1`, `"gpu_energy_wh":-0.1`, `"system_energy_wh":-1`,
		`"core_clock_mhz":-1`, `"memory_clock_mhz":-1`, `"cpu_clock_mhz":-1`, `"power_w":-1`, `"power_limit_w":-1`, `"cpu_power_w":-1`,
	} {
		e, err := d.decode([]byte(`{"type":"technical","t":1000,"data":{"cpu_temp_c":42,` + field + `}}`))
		if err == nil || e.Technical != nil || d.maxTime != 0 {
			t.Errorf("invalid package partly accepted: %s", field)
		}
	}
	e := mustDecodeV1(t, &d, `{"type":"technical","t":10,"data":{"gpu_compute_pct":0,"cpu_pct":100,"cpu_temp_c":-15,
	"ram_used_gb":null,"ram_total_gb":"+Inf","gpu_energy_wh":"NaN","power_w":"-Inf","energy_wh":-1,"fan_rpm":0,
	"fans":[{"device":"Case","id":"a","pct":"+Inf","rpm":0}],"cpu_cores_pct":[0,100,"NaN"]}}`)
	s := e.Technical
	if *s.GPUComputePct != 0 || *s.CPUPercent != 100 || s.RAMUsedGB != nil || !math.IsInf(*s.RAMTotalGB, 1) ||
		!math.IsNaN(*s.GPUEnergyWh) || !math.IsInf(*s.PowerW, -1) || !math.IsNaN(s.CPUCoresPct[2]) ||
		*s.CPUTempC != -15 || *s.EnergyWh != -1 {
		t.Fatal("valid boundary or exceptional value was changed")
	}
	if e, err := decodeRecord([]byte(`{"type":"technical","technical":{"cpu_pct":120}}`)); err != nil || e.Technical == nil {
		t.Fatalf("legacy validation changed: %v", err)
	}
	for _, value := range []string{"null", "0", "10"} {
		mustDecodeV1(t, &d, `{"type":"petri","t":20,"step":1,"data":{"model":"m","layers":1,"focus":{"layer":0,"module":"attention"},"next_focus_t":`+value+`}}`)
	}
	for _, value := range []string{"-1", "1.5", `"NaN"`} {
		if _, err := d.decode([]byte(`{"type":"petri","t":20,"step":1,"data":{"model":"m","layers":1,"focus":{"layer":0,"module":"attention"},"next_focus_t":` + value + `}}`)); err == nil {
			t.Errorf("invalid next_focus_t accepted: %s", value)
		}
	}
}

func TestV1CRLFAtLineLimitInBothReaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crlf.jsonl")
	valid := `{"type":"technical","t":20,"data":{"gpu_compute_pct":50}}`
	maxLine := valid + strings.Repeat(" ", maxJournalLine-len(valid)-1)
	body := v1Start + "\r\n" + maxLine + "\r\n" + maxLine + " " + "\r\n" + "{broken}\r\n" +
		`{"type":"technical","t":10,"data":{"gpu_temp_c":70}}` + "\r\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, follow := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		ch := make(chan Event)
		if follow {
			go FollowSource(ctx, path, ch)
		} else {
			go ReadSource(ctx, path, ch)
		}
		var times []int64
		var warnings int
		var ui pretrain.UI
		for e := range ch {
			if e.Err != nil {
				t.Fatal(e.Err)
			}
			if e.Warning != nil {
				warnings++
			}
			if e.Technical != nil {
				times = append(times, e.Packet.Time)
				ui.ObserveTechnicalPacket(*e.Technical, e.Packet)
			}
			if e.Restored {
				cancel()
			}
		}
		cancel()
		s := ui.Technical.Latest
		if len(times) != 2 || times[0] != 20 || times[1] != 10 || warnings != 2 ||
			s.GPUComputePct == nil || *s.GPUComputePct != 50 || s.GPUTempC == nil || *s.GPUTempC != 70 {
			t.Fatalf("reader damaged recovery: follow=%v times=%v warnings=%d", follow, times, warnings)
		}
	}
}

func TestExistingSyntheticJournalsRemainValid(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "examples", "*-synthetic.jsonl"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("synthetic journals: %v", err)
	}
	for _, path := range paths {
		if filepath.Base(path) == demo60 {
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ch := make(chan Event)
			go ReadSource(ctx, path, ch)
			for e := range ch {
				if e.Warning != nil || e.Err != nil {
					t.Fatalf("warning=%v error=%v", e.Warning, e.Err)
				}
			}
		})
	}
}

const demo60 = "pretrain-demo-60s-synthetic.jsonl"

func TestMinuteDemoUsesValidPacedPackets(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "examples", demo60))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxJournalLine)
	var d journalDecoder
	var count, hardware, scope, validation, attention, fixed, variable int
	var step, previousFocusAt, previousPlan, previousTime int64
	var layers []int
	var target, latestTokens *int64
	var energy float64
	ui := pretrain.UI{Tab: 4}
	for sc.Scan() {
		e, err := d.decode(sc.Bytes())
		count++
		if err != nil || !e.Data {
			t.Fatalf("demo line %d: %v", count, err)
		}
		if count == 1 && (e.Lifecycle == nil || e.Lifecycle.Kind != "start") {
			t.Fatal("missing start")
		}
		if e.Packet != nil {
			if e.Packet.Time != int64(count-2)*500 || e.Packet.Time < previousTime {
				t.Fatal("incorrect paced basis")
			}
			previousTime = e.Packet.Time
		}
		if s := e.Overview; s != nil {
			if !s.Synthetic || s.Parameters == nil || s.Layers == nil {
				t.Fatal("passport incomplete")
			}
			ui.ObserveOverviewPacket(*s, e.Packet)
		}
		if e.Lifecycle != nil {
			ui.SetRunState(*e.Lifecycle)
		}
		if s := e.Scope; s != nil {
			ui.ObserveScopePacket(*s, e.Packet)
			if !s.Synthetic || *s.Step != e.Packet.Time/100 {
				t.Fatal("scope metadata inconsistent")
			}
			scope++
			if s.ValidationLoss != nil {
				validation++
			}
			if s.TargetTokens != nil {
				target = s.TargetTokens
			}
			if s.Tokens != nil {
				latestTokens = s.Tokens
				step = *s.Step
				if *s.Tokens != step*2048 {
					t.Fatal("inconsistent token count")
				}
			}
		}
		if s := e.Technical; s != nil {
			ui.ObserveTechnicalPacket(*s, e.Packet)
			if s.Status != "SYNTHETIC" || s.GPUEnergyWh == nil || *s.GPUEnergyWh < energy {
				t.Fatal("hardware metadata or energy inconsistent")
			}
			energy = *s.GPUEnergyWh
			hardware++
		}
		if s := e.Petri; s != nil {
			ui.ObservePetriPacket(*s, e.Packet, true)
			if !s.Synthetic || len(s.Activations) != 32 || len(s.Gradients) != 32 || len(s.Activations[0]) != 64 || len(s.Gradients[0]) != 64 {
				t.Fatal("incomplete aligned probe sample")
			}
			if s.NextFocusT != nil {
				if previousPlan != 0 && (previousPlan != e.Packet.Time || e.Packet.Time-previousFocusAt < 5000) {
					t.Fatal("next focus misses its planned window")
				}
				previousPlan = *s.NextFocusT
				previousFocusAt = e.Packet.Time
				layers = append(layers, *s.Focus.Layer)
			}
			if s.Attention != nil {
				attention++
			}
		}
		if s := e.TextWall; s != nil {
			ui.ObserveTextWallPacket(*s, e.Packet)
			if !s.Synthetic || s.Generation == nil {
				t.Fatal("generation lacks metadata")
			}
			if s.Kind == "fixed" {
				fixed++
			} else {
				variable++
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 122 || d.run.Status != "completed" || d.run.Time != 60000 || *d.run.Step != step || target == nil ||
		latestTokens == nil || *target != *latestTokens || fixed < 5 || variable < 3 || validation < 5 || scope < 25 || hardware < 30 || attention < 4 || len(layers) != 10 {
		t.Fatalf("demo incomplete: lines=%d hardware=%d scope=%d validation=%d attention=%d fixed=%d variable=%d layers=%v", count, hardware, scope, validation, attention, fixed, variable, layers)
	}
	for i := 0; i < 5; i++ {
		if layers[i] != layers[i+5] {
			t.Fatal("demo does not cycle through the same layers")
		}
	}
	for _, size := range [][2]int{{80, 24}, {160, 50}, {240, 70}} {
		var f render.Frame
		for tab, label := range pretrain.Tabs {
			ui.Tab = tab
			f.Resize(size[0], size[1])
			ui.Draw(&f)
			var title strings.Builder
			for _, cell := range f.Cells[2*f.W : 3*f.W] {
				title.WriteRune(cell.Rune)
			}
			if !strings.Contains(title.String(), label+" [SYNTHETIC DATA]") {
				t.Errorf("size %v: synthetic label missing for %s", size, label)
			}
		}
	}
}

func BenchmarkDecodeV1Petri32x64(b *testing.B) {
	f, err := os.Open(filepath.Join("..", "..", "examples", demo60))
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxJournalLine)
	var line []byte
	for sc.Scan() {
		if strings.Contains(sc.Text(), `"type":"petri"`) && strings.Contains(sc.Text(), `"module":"mlp"`) {
			line = append([]byte(nil), sc.Bytes()...)
			break
		}
	}
	if len(line) == 0 {
		b.Fatalf("benchmark fixture missing: %v", sc.Err())
	}
	var d journalDecoder
	mustDecodeV1(b, &d, v1Start)
	b.ReportAllocs()
	b.SetBytes(int64(len(line)))
	b.ResetTimer()
	for range b.N {
		if _, err := d.decode(line); err != nil {
			b.Fatal(err)
		}
	}
}
