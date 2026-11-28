package pretrain

import (
	"github.com/Koshling/kli-petri/internal/render"
	"strings"
	"testing"
	"time"
)

func TestTabsAndLayout(t *testing.T) {
	u := &UI{}
	for _, size := range [][2]int{{1, 1}, {3, 2}, {8, 4}, {80, 24}, {160, 50}, {240, 70}} {
		var f render.Frame
		f.Resize(size[0], size[1])
		u.Draw(&f)
		if len(f.Cells) != size[0]*size[1] {
			t.Fatal(size)
		}
	}
	for i := 1; i <= 5; i++ {
		u.Key(rune('0' + i))
		if u.Tab != i-1 {
			t.Fatal(i)
		}
	}
	if u.Key('9') {
		t.Fatal("invalid key changed tab")
	}
}

func TestTechnicalCardsAndCenteredShared(t *testing.T) {
	u := &UI{Tab: 2}
	sample := TechnicalSample{
		GPUComputePct: readingPtr(30), MemoryControllerPct: readingPtr(40),
		VRAMUsedGB: readingPtr(6), VRAMTotalGB: readingPtr(8), PowerW: readingPtr(100), PowerLimitW: readingPtr(145),
		CoreClockMHz: readingPtr(1800), CPUClockMHz: readingPtr(3100),
		CPUPercent: readingPtr(25), RAMUsedGB: readingPtr(12), RAMTotalGB: readingPtr(32),
		FanRPM: readingPtr(1200), Fan2RPM: readingPtr(1500), GPUTempC: readingPtr(62),
		HotspotC: readingPtr(74), VRAMTempC: readingPtr(68), CPUCoresPct: []float64{25, 50},
	}
	u.Observe(sample)
	sample.GPUComputePct, sample.CoreClockMHz, sample.CPUClockMHz = readingPtr(75), readingPtr(1900), readingPtr(3900)
	u.Observe(sample)
	var f render.Frame
	f.Resize(160, 50)
	u.Draw(&f)
	row := func(y int) string { return technicalRow(&f, y) }
	for _, item := range []struct {
		y     int
		label string
	}{
		{4, "Extra"}, {6, "GPU COMPUTE"}, {6, "MEM CONTROLLER"}, {7, "[===="},
		{12, "VRAM"}, {12, "GPU POWER"}, {14, "6.0 / 8.0 GB"},
		{16, "Shared"}, {17, "GPU COMPUTE HISTORY"}, {17, "CPU CLOCK"}, {18, "█"},
		{19, "3900 MHz"}, {21, "CORE CLOCK"}, {23, "1900 MHz"},
		{21, "LOGICAL CORES"}, {22, "01  50%"},
	} {
		if !strings.Contains(row(item.y), item.label) {
			t.Errorf("row %d missing %q", item.y, item.label)
		}
	}
	p := u.Technical.shared
	if p.h != 34 || p.x != 36 || p.w != 88 {
		t.Fatalf("unexpected Shared geometry at 160x50: %+v", p)
	}
	if gap := []rune(row(15)); strings.TrimSpace(string(gap[1:159])) != "" {
		t.Fatal("the row between the second card row and Shared is not blank")
	}
	for y := 16; y < 49; y++ {
		cells := []rune(row(y))
		if cells[0] != '|' || cells[159] != '|' {
			t.Fatalf("wing outline interrupted on row %d", y)
		}
		for _, wing := range []string{string(cells[1:36]), string(cells[124:159])} {
			if strings.HasPrefix(strings.TrimSpace(wing), "----") {
				t.Fatalf("internal wing border on row %d", y)
			}
		}
	}
	if sensors := row(18); !strings.Contains(sensors, "HOTSPOT") || !strings.Contains(sensors, "VRAM") {
		t.Fatal("temperature gauges should begin at the top of Shared")
	}
	firstFanRow := -1
	for y := 17; y < 49; y++ {
		if line := row(y); strings.Contains(line, "FAN 1") && strings.Contains(line, "FAN 2") {
			firstFanRow = y
			break
		}
	}
	if firstFanRow < 18+p.layout.temps.rows() {
		t.Fatal("both fans should appear below the temperature gauges")
	}
}

func TestTechnicalGaugeAndAnimation(t *testing.T) {
	temp, rpm := 63.0, 1500.0
	u := &UI{Tab: 2}
	u.Observe(TechnicalSample{GPUTempC: &temp, FanRPM: &rpm, Status: "SYNTHETIC"})
	var f render.Frame
	f.Resize(80, 24)
	u.Draw(&f)
	if !u.Animating() {
		t.Fatal("fan should animate")
	}
	foundGauge := false
	for _, c := range f.Cells {
		if c.Rune == 'O' {
			foundGauge = true
			break
		}
	}
	if !foundGauge {
		t.Fatal("gauge absent at 80x24")
	}
	old := u.Technical.fans[0].phase
	u.Tick(time.Second / 30)
	if u.Technical.fans[0].phase == old {
		t.Fatal("fan did not advance")
	}
	u.Tab = 0
	if u.Animating() {
		t.Fatal("hidden fan still animates")
	}
}
