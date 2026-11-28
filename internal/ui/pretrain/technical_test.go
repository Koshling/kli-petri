package pretrain

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Koshling/kli-petri/internal/render"
)

func readingPtr(v float64) *float64 { return &v }

func technicalRow(f *render.Frame, y int) string {
	var b strings.Builder
	for _, c := range f.Cells[y*f.W : (y+1)*f.W] {
		r := c.Rune
		if r == 0 {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}

func TestTechnicalAdaptiveSensorBounds(t *testing.T) {
	s := TechnicalSample{
		GPUComputePct: readingPtr(75), CPUPercent: readingPtr(70),
		TrainingCPUPct: readingPtr(35), CPUComparable: true,
		PCIeRXMBps: readingPtr(300), PCIeTXMBps: readingPtr(100),
		CPUClockMHz: readingPtr(4200), CPUPowerW: readingPtr(80),
		SharedGPUUsedGB: readingPtr(1.4), SharedGPUTotalGB: readingPtr(32),
	}
	for i := 0; i < maxTechnicalSensors; i++ {
		s.Fans = append(s.Fans, FanSample{Sensor: Sensor{fmt.Sprint(i), fmt.Sprintf("Fan%02d", i), "Case"}, Percent: readingPtr(50)})
		s.Temperatures = append(s.Temperatures, TemperatureSample{
			Sensor: Sensor{fmt.Sprint(i), fmt.Sprintf("Sensor%02d", i), "GPU"}, Celsius: readingPtr(63), ThrottleC: readingPtr(83),
		})
	}
	for _, size := range [][2]int{{80, 24}, {119, 55}, {120, 36}, {160, 50}, {240, 70}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			u := &UI{Tab: 2}
			u.Observe(s)
			var f render.Frame
			f.Resize(size[0], size[1])
			u.Draw(&f)
			p := u.Technical.shared
			y := f.H - p.h
			if p.layout.temps.shown < 1 ||
				p.layout.fans.rows()+p.layout.temps.rows() > p.h-2 {
				t.Fatalf("invalid sensor layout: %+v", p)
			}
			if p.layout.overflow && !strings.Contains(technicalRow(&f, f.H-1), "temps") {
				t.Fatal("collapsed sensors are not indicated")
			}
			for row := y + 1; row < f.H-1; row++ {
				if f.Cells[row*f.W+p.x].Rune != '|' || f.Cells[row*f.W+p.x+p.w-1].Rune != '|' {
					t.Fatalf("Shared content overwrote its edge on row %d", row)
				}
			}
			withoutFans := (&TechnicalState{temps: u.Technical.temps}).sensorLayout(p.w-4, u.Technical.sensorRows(p.h))
			if p.layout.temps != withoutFans.temps {
				t.Fatal("adding fans displaced or shrank temperatures")
			}
			u.Tick(time.Second / 3)
			for i, fan := range u.Technical.fans {
				if (fan.phase > 0) != (i < p.layout.fans.shown) {
					t.Fatalf("fan %d animation does not match visibility", i)
				}
			}
			if p.layout.fans.shown == 0 && u.Animating() {
				t.Fatal("the ticker should stop when temperatures occupy the entire panel")
			}
			var rows []string
			for row := 4; row < f.H; row++ {
				rows = append(rows, strings.ToLower(technicalRow(&f, row)))
			}
			for _, want := range []string{"pcie rx", "pcie tx", "cpu clock", "cpu power", "shared gpu"} {
				if !strings.Contains(strings.Join(rows, "\n"), want) {
					t.Errorf("missing %q", want)
				}
			}
			// A dropped sample preserves layout, thresholds and the known sensor order.
			u.Observe(TechnicalSample{})
			clear(f.Cells)
			u.Draw(&f)
			if u.Technical.shared != p || u.Animating() ||
				u.Technical.temps[0].Celsius != nil || u.Technical.temps[0].ThrottleC == nil {
				t.Fatal("missing sample changed layout or left a stale reading")
			}
		})
	}
}

func TestTechnicalResourceSplit(t *testing.T) {
	var f render.Frame
	f.Resize(12, 1)
	m := technicalMetric{current: readingPtr(75), process: readingPtr(25), capacity: 100, comparable: true}
	m.drawBar(&f, 0, 0, f.W)
	for _, check := range []struct {
		column int
		r      rune
		color  render.Color
	}{{1, '#', render.BrightWhite}, {5, '=', render.White}, {10, '.', render.BrightBlack}} {
		if got := f.Cells[check.column]; got.Rune != check.r || got.FG != check.color {
			t.Fatalf("unexpected segment at %d: %+v", check.column, got)
		}
	}
	for _, bad := range []technicalMetric{
		{current: m.current, process: m.process, capacity: 100},
		{current: m.current, process: readingPtr(80), capacity: 100, comparable: true},
		{current: m.current, capacity: 100, comparable: true},
	} {
		bad.drawBar(&f, 0, 0, f.W)
		if f.Cells[1].Rune != '=' {
			t.Fatal("incomparable or missing process reading changed total bar")
		}
	}
}

func TestTechnicalActualAndTargetFanSpeed(t *testing.T) {
	u := &UI{Tab: 2}
	u.Observe(TechnicalSample{Fans: []FanSample{
		{Sensor: Sensor{"target", "Target", "Case"}, TargetPct: readingPtr(70)},
		{Sensor: Sensor{"actual", "Actual", "CPU"}, Percent: readingPtr(50)},
		{Sensor: Sensor{"stopped", "Stopped", "GPU"}, RPM: readingPtr(0), Percent: readingPtr(50)},
	}})
	var f render.Frame
	f.Resize(160, 50)
	u.Draw(&f)
	u.Tick(time.Second / 3)
	fans := u.Technical.fans
	if fans[0].phase != 0 || fans[1].phase <= 0 || fans[2].phase != 0 {
		t.Fatalf("unexpected fan phases: %+v", fans)
	}
	for y := 0; y < f.H; y++ {
		row := technicalRow(&f, y)
		if strings.Contains(row, "-- RPM") {
			t.Fatal("invented an RPM reading")
		}
	}
	f.Resize(15, 10)
	u.Draw(&f)
	if u.Animating() {
		t.Fatal("hidden rotors keep the ticker active")
	}
}

func TestTechnicalTemperatureThresholds(t *testing.T) {
	var f render.Frame
	f.Resize(24, 7)
	s := TemperatureSample{Sensor: Sensor{"gpu", "GPU", "GPU"}, Celsius: readingPtr(90), ShutdownC: readingPtr(100)}
	drawTemperature(&f, 0, 0, f.W, f.H, s)
	for _, c := range f.Cells {
		if c.Rune == '!' || c.FG == render.BrightYellow {
			t.Fatal("shutdown threshold styled as throttling")
		}
	}
	s.ThrottleC = readingPtr(83)
	clear(f.Cells)
	drawTemperature(&f, 0, 0, f.W, f.H, s)
	if !strings.Contains(technicalRow(&f, 6), "90 C T:83 S:100") {
		t.Fatal("threshold values absent")
	}
	for _, c := range f.Cells {
		if c.Rune == '!' && c.FG == render.BrightYellow {
			return
		}
	}
	t.Fatal("no throttle marker on the scale")
}

func TestTechnicalCPUClockHistoryUsesMeasuredPackets(t *testing.T) {
	var u UI
	for i := range technicalHistoryLimit + 5 {
		s, p := packetFor[TechnicalSample](t, fmt.Sprintf(`{"cpu_clock_mhz":%d}`, 3000+i), int64(i*2))
		u.ObserveTechnicalPacket(s, p)
	}
	absent, p := packetFor[TechnicalSample](t, `{"gpu_compute_pct":60}`, 80)
	u.ObserveTechnicalPacket(absent, p)
	late, p := packetFor[TechnicalSample](t, `{"cpu_clock_mhz":2999}`, 53)
	u.ObserveTechnicalPacket(late, p)
	h := u.Technical.History[historyCPUClock]
	if len(h) != technicalHistoryLimit || h[len(h)-2].time != 54 || h[len(h)-3].value != 2999 ||
		h[len(h)-1].time != 56 || *u.Technical.Latest.CPUClockMHz != 3028 {
		t.Fatalf("unexpected CPU clock history: %+v", h)
	}
}
