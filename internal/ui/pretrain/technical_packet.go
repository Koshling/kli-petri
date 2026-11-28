package pretrain

import (
	"encoding/json"
)

func (u *UI) ObserveTechnicalPacket(sample TechnicalSample, p *Packet) {
	if p == nil {
		u.Observe(sample)
		return
	}
	t := &u.Technical
	t.Seen = true
	t.synthetic = t.synthetic || sample.Status == "SYNTHETIC"
	t.observeMeasurements(sample, p, p.Time)
	mergeFields(&t.Latest, &sample, p.Fields, t.packetTimes[:], p.Time,
		"fans", "temperatures", "training_cpu_comparable", "training_ram_comparable", "training_vram_comparable")
	for i, pair := range [...]struct {
		current, part, capacity, flag string
		result                        *bool
		confirmed                     bool
	}{
		{"cpu_pct", "training_cpu_pct", "", "training_cpu_comparable", &t.Latest.CPUComparable, sample.CPUComparable},
		{"ram_used_gb", "training_ram_gb", "ram_total_gb", "training_ram_comparable", &t.Latest.RAMComparable, sample.RAMComparable},
		{"vram_used_gb", "training_vram_gb", "vram_total_gb", "training_vram_comparable", &t.Latest.VRAMComparable, sample.VRAMComparable},
	} {
		accepted := func(name string) bool {
			return p.Fields.Has(name) && fieldTime(&sample, t.packetTimes[:], name) == p.Time
		}
		flag := p.Fields.Has(pair.flag) && p.Time >= t.pairTimes[i]
		if flag {
			t.pairTimes[i] = p.Time
		}
		if flag || accepted(pair.current) || accepted(pair.part) || accepted(pair.capacity) {
			*pair.result = flag && pair.confirmed && accepted(pair.current) && !p.Fields.Null(pair.current) &&
				accepted(pair.part) && !p.Fields.Null(pair.part)
		}
	}
	for group, cards := range [...][][]string{
		{
			{"gpu_compute_pct"}, {"memory_controller_pct"}, {"vram_used_gb", "vram_total_gb", "training_vram_gb"},
			{"power_w", "power_limit_w"}, {"core_clock_mhz"}, {"memory_clock_mhz"}, {"power_w"},
			{"pcie_rx_mb_s"}, {"pcie_tx_mb_s"}, {"shared_gpu_used_gb", "shared_gpu_total_gb"}, {"gpu_energy_wh"},
		},
		{
			{"cpu_pct", "training_cpu_pct"}, {"ram_used_gb", "ram_total_gb", "training_ram_gb"}, {"cpu_pct"}, {"ram_used_gb"},
			{"cpu_clock_mhz"}, {"cpu_power_w"}, {"system_energy_wh"}, {"energy_wh"},
		},
	} {
		for i, names := range cards {
			for _, name := range names {
				if p.Fields.Has(name) {
					t.known[group] |= 1 << i
				}
			}
		}
	}
	if p.Fields.Has("cpu_cores_pct") {
		t.known[otherGroup] |= logicalCoresKnown
	}
	t.observePacketSensors(sample, p)
}

func (t *TechnicalState) observeMeasurements(s TechnicalSample, p *Packet, at int64) {
	for i, item := range [...]struct {
		name  string
		value *float64
	}{
		{"gpu_compute_pct", s.GPUComputePct}, {"memory_controller_pct", s.MemoryControllerPct},
		{"core_clock_mhz", s.CoreClockMHz}, {"memory_clock_mhz", s.MemoryClockMHz},
		{"power_w", s.PowerW}, {"cpu_pct", s.CPUPercent}, {"ram_used_gb", s.RAMUsedGB},
		{"cpu_clock_mhz", s.CPUClockMHz},
	} {
		if item.value == nil || p != nil && !p.Fields.Has(item.name) {
			continue
		}
		t.History[i] = insertPoint(t.History[i], timedPoint{time: at, value: *item.value}, technicalHistoryLimit)
		switch i {
		case historyGPUCompute:
			t.stats[0].observe(item.value)
		case historyCPU:
			t.stats[1].observe(item.value)
		case historyGPUPower:
			t.stats[2].observe(item.value)
		}
	}
}

var clearedFan = Fields{"rpm": nil, "pct": nil, "target_pct": nil}
var clearedTemp = Fields{"celsius": nil, "throttle_c": nil, "shutdown_c": nil}

func (t *TechnicalState) observePacketSensors(s TechnicalSample, p *Packet) {
	at := p.Time
	if p.Fields.Null("fans") && at >= t.fanClear {
		t.fanClear = at
		for i := range t.fans {
			mergeFields(&t.fans[i].FanSample, &FanSample{}, clearedFan, t.fanTimes[i][:], at)
		}
	}
	if p.Fields.Null("temperatures") && at >= t.tempClear {
		t.tempClear = at
		for i := range t.temps {
			mergeFields(&t.temps[i], &TemperatureSample{}, clearedTemp, t.tempTimes[i][:], at)
		}
	}
	// Decode only the presence of fields for the already validated sensor objects.
	var fanFields, tempFields []Fields
	if len(s.Fans) != 0 {
		_ = json.Unmarshal(p.Fields["fans"], &fanFields)
	}
	if len(s.Temperatures) != 0 {
		_ = json.Unmarshal(p.Fields["temperatures"], &tempFields)
	}
	for i, f := range s.Fans {
		t.mergeFan(f, fanFields[i], at)
	}
	for i, v := range s.Temperatures {
		t.mergeTemperature(v, tempFields[i], at)
	}
	for _, f := range [...]struct {
		s        FanSample
		rpm, pct string
	}{
		{FanSample{Sensor: Sensor{"fan1", "FAN 1", "GPU"}, RPM: s.FanRPM, Percent: s.FanPct}, "fan_rpm", "fan_pct"},
		{FanSample{Sensor: Sensor{"fan2", "FAN 2", "GPU"}, RPM: s.Fan2RPM, Percent: s.Fan2Pct}, "fan2_rpm", "fan2_pct"},
	} {
		if p.Fields.Has(f.rpm) || p.Fields.Has(f.pct) {
			present := Fields{}
			if p.Fields.Has(f.rpm) {
				present["rpm"] = nil
			}
			if p.Fields.Has(f.pct) {
				present["pct"] = nil
			}
			t.mergeFan(f.s, present, at)
		}
	}
	for _, v := range [...]struct {
		s     TemperatureSample
		field string
	}{
		{TemperatureSample{Sensor: Sensor{"core", "GPU", "GPU"}, Celsius: s.GPUTempC}, "gpu_temp_c"},
		{TemperatureSample{Sensor: Sensor{"hotspot", "HOTSPOT", "GPU"}, Celsius: s.HotspotC}, "hotspot_c"},
		{TemperatureSample{Sensor: Sensor{"vram", "VRAM", "GPU"}, Celsius: s.VRAMTempC}, "vram_temp_c"},
		{TemperatureSample{Sensor: Sensor{"package", "CPU", "CPU"}, Celsius: s.CPUTempC}, "cpu_temp_c"},
	} {
		if p.Fields.Has(v.field) {
			t.mergeTemperature(v.s, Fields{"celsius": nil}, at)
		}
	}
}

func (t *TechnicalState) mergeFan(s FanSample, fields Fields, at int64) {
	if at < t.fanClear {
		return
	}
	i := 0
	for ; i < len(t.fans); i++ {
		if sameSensor(t.fans[i].Sensor, s.Sensor) {
			break
		}
	}
	if i == len(t.fans) {
		if i == maxTechnicalSensors {
			return
		}
		t.fans = append(t.fans, fanState{FanSample: FanSample{Sensor: s.Sensor}})
	}
	mergeFields(&t.fans[i].FanSample, &s, fields, t.fanTimes[i][:], at, "id", "device")
}

func (t *TechnicalState) mergeTemperature(s TemperatureSample, fields Fields, at int64) {
	if at < t.tempClear {
		return
	}
	i := 0
	for ; i < len(t.temps); i++ {
		if sameSensor(t.temps[i].Sensor, s.Sensor) {
			break
		}
	}
	if i == len(t.temps) {
		if i == maxTechnicalSensors {
			return
		}
		t.temps = append(t.temps, TemperatureSample{Sensor: s.Sensor})
	}
	mergeFields(&t.temps[i], &s, fields, t.tempTimes[i][:], at, "id", "device")
}

func technicalSpark(points []timedPoint, width int) string {
	var values [technicalHistoryLimit]float64
	for i, p := range points {
		values[i] = p.value
	}
	return spark(values[:len(points)], width)
}
