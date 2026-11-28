package pretrain

import (
	"fmt"
	"math"
	"strings"
)

// TechnicalSample is a hardware packet. Packet carries field presence for v1.
type TechnicalSample struct {
	GPUComputePct       *float64            `json:"gpu_compute_pct"`
	MemoryControllerPct *float64            `json:"memory_controller_pct"`
	VRAMUsedGB          *float64            `json:"vram_used_gb"`
	VRAMTotalGB         *float64            `json:"vram_total_gb"`
	CoreClockMHz        *float64            `json:"core_clock_mhz"`
	MemoryClockMHz      *float64            `json:"memory_clock_mhz"`
	PowerW              *float64            `json:"power_w"`
	PowerLimitW         *float64            `json:"power_limit_w"`
	CPUPercent          *float64            `json:"cpu_pct"`
	CPUCoresPct         []float64           `json:"cpu_cores_pct"`
	RAMUsedGB           *float64            `json:"ram_used_gb"`
	RAMTotalGB          *float64            `json:"ram_total_gb"`
	EnergyWh            *float64            `json:"energy_wh"`
	GPUEnergyWh         *float64            `json:"gpu_energy_wh"`
	GPUTempC            *float64            `json:"gpu_temp_c"`
	FanRPM              *float64            `json:"fan_rpm"`
	FanPct              *float64            `json:"fan_pct"`
	Fan2RPM             *float64            `json:"fan2_rpm"`
	Fan2Pct             *float64            `json:"fan2_pct"`
	HotspotC            *float64            `json:"hotspot_c"`
	VRAMTempC           *float64            `json:"vram_temp_c"`
	PCIeRXMBps          *float64            `json:"pcie_rx_mb_s"`
	PCIeTXMBps          *float64            `json:"pcie_tx_mb_s"`
	TrainingCPUPct      *float64            `json:"training_cpu_pct"`
	TrainingRAMGB       *float64            `json:"training_ram_gb"`
	TrainingVRAMGB      *float64            `json:"training_vram_gb"`
	CPUComparable       bool                `json:"training_cpu_comparable"`
	RAMComparable       bool                `json:"training_ram_comparable"`
	VRAMComparable      bool                `json:"training_vram_comparable"`
	SharedGPUUsedGB     *float64            `json:"shared_gpu_used_gb"`
	SharedGPUTotalGB    *float64            `json:"shared_gpu_total_gb"`
	CPUClockMHz         *float64            `json:"cpu_clock_mhz"`
	CPUPowerW           *float64            `json:"cpu_power_w"`
	CPUTempC            *float64            `json:"cpu_temp_c"`
	SystemEnergyWh      *float64            `json:"system_energy_wh"`
	Fans                []FanSample         `json:"fans"`
	Temperatures        []TemperatureSample `json:"temperatures"`
	Status              string              `json:"status"`
}

// Sensor identity is scoped to its device. A descriptor can arrive before a reading.
type Sensor struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Device string `json:"device"`
}

type FanSample struct {
	Sensor
	RPM       *float64 `json:"rpm"`
	Percent   *float64 `json:"pct"`
	TargetPct *float64 `json:"target_pct"`
}

type TemperatureSample struct {
	Sensor
	Celsius   *float64 `json:"celsius"`
	ThrottleC *float64 `json:"throttle_c"`
	ShutdownC *float64 `json:"shutdown_c"`
}

const maxTechnicalSensors = 24

type fanState struct {
	FanSample
	phase float64
}

type TechnicalState struct {
	Seen                    bool
	synthetic               bool
	Latest                  TechnicalSample
	History                 [technicalHistoryCount][]timedPoint
	packetTimes             [48]int64
	pairTimes               [3]int64
	fanTimes, tempTimes     [maxTechnicalSensors][6]int64
	fanClear, tempClear     int64
	legacyTime              int64
	stats                   [3]resourceStats
	known                   [2]uint32
	fans                    []fanState
	temps                   []TemperatureSample
	modernFans, modernTemps bool
	visibleFans             int
	shared                  sharedPanel
}

type resourceStats struct {
	count      uint64
	mean, peak float64
}

func (s *resourceStats) observe(v *float64) {
	if v == nil || *v < 0 || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return
	}
	s.count++
	s.mean += (*v - s.mean) / float64(s.count)
	s.peak = max(s.peak, *v)
}

// Validate bounds the collections and metadata before a record enters the UI.
func (s TechnicalSample) Validate() error {
	if len(s.Fans) > maxTechnicalSensors || len(s.Temperatures) > maxTechnicalSensors {
		return fmt.Errorf("technical records allow at most %d fans and %d temperatures", maxTechnicalSensors, maxTechnicalSensors)
	}
	if len(s.CPUCoresPct) > 1024 || len(s.Status) > 256 {
		return fmt.Errorf("technical records allow at most 1024 logical cores and 256 bytes of status")
	}
	if err := validateSensors(s.Fans, func(f FanSample) Sensor { return f.Sensor }); err != nil {
		return fmt.Errorf("technical fans: %w", err)
	}
	if err := validateSensors(s.Temperatures, func(t TemperatureSample) Sensor { return t.Sensor }); err != nil {
		return fmt.Errorf("technical temperatures: %w", err)
	}
	return nil
}

// ValidatePacket also checks finite v1 readings. Legacy journals retain their
// original acceptance rules, and exceptional numeric states remain distinct.
func (s TechnicalSample) ValidatePacket() error {
	if err := s.Validate(); err != nil {
		return err
	}
	for _, field := range [...]struct {
		name  string
		value *float64
	}{
		{"gpu_compute_pct", s.GPUComputePct}, {"memory_controller_pct", s.MemoryControllerPct},
		{"cpu_pct", s.CPUPercent}, {"training_cpu_pct", s.TrainingCPUPct}, {"fan_pct", s.FanPct}, {"fan2_pct", s.Fan2Pct},
	} {
		if finiteReading(field.value) && !validPercent(*field.value) {
			return fmt.Errorf("technical %s out of range [0,100]", field.name)
		}
	}
	for i, reading := range s.CPUCoresPct {
		if finite(reading) && !validPercent(reading) {
			return fmt.Errorf("technical cpu_cores_pct[%d] out of range [0,100]", i)
		}
	}
	for _, fan := range s.Fans {
		if finiteReading(fan.RPM) && *fan.RPM < 0 ||
			finiteReading(fan.Percent) && !validPercent(*fan.Percent) ||
			finiteReading(fan.TargetPct) && !validPercent(*fan.TargetPct) {
			return fmt.Errorf("technical fan %q on %q has out-of-range RPM or percent", fan.ID, fan.Device)
		}
	}
	for _, field := range [...]struct {
		name  string
		value *float64
	}{
		{"vram_total_gb", s.VRAMTotalGB}, {"ram_total_gb", s.RAMTotalGB}, {"shared_gpu_total_gb", s.SharedGPUTotalGB},
	} {
		if finiteReading(field.value) && *field.value <= 0 {
			return fmt.Errorf("technical %s must be positive", field.name)
		}
	}
	for _, field := range [...]struct {
		name  string
		value *float64
	}{
		{"vram_used_gb", s.VRAMUsedGB}, {"ram_used_gb", s.RAMUsedGB}, {"training_ram_gb", s.TrainingRAMGB},
		{"training_vram_gb", s.TrainingVRAMGB}, {"shared_gpu_used_gb", s.SharedGPUUsedGB},
		{"core_clock_mhz", s.CoreClockMHz}, {"memory_clock_mhz", s.MemoryClockMHz}, {"cpu_clock_mhz", s.CPUClockMHz},
		{"power_w", s.PowerW}, {"power_limit_w", s.PowerLimitW}, {"cpu_power_w", s.CPUPowerW},
		{"pcie_rx_mb_s", s.PCIeRXMBps}, {"pcie_tx_mb_s", s.PCIeTXMBps},
		{"gpu_energy_wh", s.GPUEnergyWh}, {"system_energy_wh", s.SystemEnergyWh}, {"fan_rpm", s.FanRPM}, {"fan2_rpm", s.Fan2RPM},
	} {
		if finiteReading(field.value) && *field.value < 0 {
			return fmt.Errorf("technical %s must be nonnegative", field.name)
		}
	}
	return nil
}

func validPercent(v float64) bool { return 0 <= v && v <= 100 }

func validateSensors[T any](items []T, descriptor func(T) Sensor) error {
	for i, item := range items {
		s := descriptor(item)
		if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Device) == "" ||
			len(s.ID) > 64 || len(s.Device) > 64 || len(s.Name) > 64 {
			return fmt.Errorf("sensor %d requires id and device and allows 64 bytes per descriptor field", i)
		}
		for _, previous := range items[:i] {
			if sameSensor(s, descriptor(previous)) {
				return fmt.Errorf("duplicate sensor %q on %q", s.ID, s.Device)
			}
		}
	}
	return nil
}

func sameSensor(a, b Sensor) bool { return a.ID == b.ID && a.Device == b.Device }

func (t *TechnicalState) observeSensors(s TechnicalSample) {
	for i := range t.fans {
		t.fans[i].RPM, t.fans[i].Percent, t.fans[i].TargetPct = nil, nil, nil
	}
	for i := range t.temps {
		t.temps[i].Celsius = nil
	}
	if s.Fans != nil {
		if !t.modernFans {
			t.fans = t.fans[:0]
			t.modernFans = true
		}
		for _, fan := range s.Fans {
			t.observeFan(fan)
		}
	} else if !t.modernFans {
		for _, fan := range [...]FanSample{
			{Sensor: Sensor{"fan1", "FAN 1", "GPU"}, RPM: s.FanRPM, Percent: s.FanPct},
			{Sensor: Sensor{"fan2", "FAN 2", "GPU"}, RPM: s.Fan2RPM, Percent: s.Fan2Pct},
		} {
			if fan.RPM != nil || fan.Percent != nil {
				t.observeFan(fan)
			}
		}
	}
	if s.Temperatures != nil {
		if !t.modernTemps {
			t.temps = t.temps[:0]
			t.modernTemps = true
		}
		for _, temp := range s.Temperatures {
			t.observeTemperature(temp)
		}
	} else if !t.modernTemps {
		for _, temp := range [...]TemperatureSample{
			{Sensor: Sensor{"core", "GPU", "GPU"}, Celsius: s.GPUTempC},
			{Sensor: Sensor{"hotspot", "HOTSPOT", "GPU"}, Celsius: s.HotspotC},
			{Sensor: Sensor{"vram", "VRAM", "GPU"}, Celsius: s.VRAMTempC},
			{Sensor: Sensor{"package", "CPU", "CPU"}, Celsius: s.CPUTempC},
		} {
			if temp.Celsius != nil {
				t.observeTemperature(temp)
			}
		}
	}
}

func (t *TechnicalState) observeFan(fan FanSample) {
	for i := range t.fans {
		old := &t.fans[i]
		if sameSensor(old.Sensor, fan.Sensor) {
			if fan.Name == "" {
				fan.Name = old.Name
			}
			old.FanSample = fan
			return
		}
	}
	if len(t.fans) < maxTechnicalSensors {
		t.fans = append(t.fans, fanState{FanSample: fan})
	}
}

func (t *TechnicalState) observeTemperature(temp TemperatureSample) {
	for i := range t.temps {
		old := &t.temps[i]
		if sameSensor(old.Sensor, temp.Sensor) {
			if temp.Name == "" {
				temp.Name = old.Name
			}
			if temp.ThrottleC == nil {
				temp.ThrottleC = old.ThrottleC
			}
			if temp.ShutdownC == nil {
				temp.ShutdownC = old.ShutdownC
			}
			*old = temp
			return
		}
	}
	if len(t.temps) < maxTechnicalSensors {
		t.temps = append(t.temps, temp)
	}
}

func (u *UI) Observe(s TechnicalSample) {
	t := &u.Technical
	t.Seen = true
	t.synthetic = t.synthetic || s.Status == "SYNTHETIC"
	t.observeSensors(s)
	// Keep one copy of the sensor set; Latest holds the current scalar readings.
	s.Fans, s.Temperatures = nil, nil
	t.Latest = s
	for group, metrics := range s.metrics() {
		for i, m := range metrics {
			if m.current != nil || m.limit != nil || m.process != nil {
				t.known[group] |= 1 << i
			}
		}
	}
	if len(s.CPUCoresPct) != 0 {
		t.known[1] |= logicalCoresKnown
	}
	t.legacyTime++
	t.observeMeasurements(s, nil, t.legacyTime)
}
