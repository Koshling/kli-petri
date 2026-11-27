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
	compute, controller, clock, rpm, temp := 75.0, 40.0, 1800.0, 1200.0, 62.0
	u := &UI{Tab: 2}
	u.Observe(TechnicalSample{GPUComputePct: &compute, MemoryControllerPct: &controller, CoreClockMHz: &clock, FanRPM: &rpm, GPUTempC: &temp})
	clock = 1900
	u.Observe(TechnicalSample{GPUComputePct: &compute, MemoryControllerPct: &controller, CoreClockMHz: &clock, FanRPM: &rpm, GPUTempC: &temp})
	var f render.Frame
	f.Resize(160, 50)
	u.Draw(&f)
	row := func(y int) string {
		var b strings.Builder
		for _, c := range f.Cells[y*f.W : (y+1)*f.W] {
			if c.Rune == 0 {
				b.WriteByte(' ')
			} else {
				b.WriteRune(c.Rune)
			}
		}
		return b.String()
	}
	if !strings.Contains(row(6), "GPU COMPUTE") || !strings.Contains(row(6), "MEM CONTROLLER") {
		t.Fatal("cards not paired")
	}
	if !strings.Contains(row(7), "[====") {
		t.Fatal("progress bar absent")
	}
	if !strings.Contains(row(36), "CORE CLOCK") || !strings.Contains(row(36), "█") ||
		!strings.Contains(row(37), "1900 MHz") {
		t.Fatal("clock label and history should share a row above the reading")
	}
	if header := row(35); !strings.Contains(header, "Shared") ||
		strings.Index(header, "Shared") < 36 || strings.Index(header, "Shared") >= 124 {
		t.Fatal("Shared should be inset equally on both sides")
	}
	if sides := row(36); !strings.Contains(sides[:36], "CORE CLOCK") ||
		!strings.Contains(row(39)[124:], "LOGICAL CORES") || sides[0] != '|' || sides[len(sides)-1] != '|' {
		t.Fatal("GPU and Other should continue alongside Shared")
	}
	if sensors := row(40); !strings.Contains(sensors, "GPU") || !strings.Contains(sensors, "HOTSPOT") || !strings.Contains(sensors, "VRAM") {
		t.Fatal("three temperature sensors should be inside Shared")
	}
	if fans := row(36); !strings.Contains(fans, "FAN 1") || !strings.Contains(fans, "FAN 2") {
		t.Fatal("both fan slots should be above the sensors in Shared")
	}
}

func TestTechnicalGaugeAndAnimation(t *testing.T) {
	temp, rpm := 63.0, 1500.0
	u := &UI{Tab: 2}
	u.Observe(TechnicalSample{GPUTempC: &temp, FanRPM: &rpm, Status: "SYNTHETIC"})
	if !u.Animating() {
		t.Fatal("fan should animate")
	}
	var f render.Frame
	f.Resize(80, 24)
	u.Draw(&f)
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
	old := u.Technical.FanPhase
	u.Tick(time.Second / 30)
	if u.Technical.FanPhase == old {
		t.Fatal("fan did not advance")
	}
	u.Tab = 0
	if u.Animating() {
		t.Fatal("hidden fan still animates")
	}
}
