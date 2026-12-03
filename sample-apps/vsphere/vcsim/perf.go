package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/soap"
	"github.com/vmware/govmomi/vim25/types"
)

type counter struct {
	// base is the average value of one device, or of the entity when the
	// counter has no devices.
	base    float64
	devices func(e *entity) []string
	// aggregate adds the entity-wide series, with instance "", that vCenter
	// reports beside the devices: their sum, or for "latest" counters their
	// maximum.
	aggregate bool
}

func nics(e *entity) []string  { return e.nics }
func disks(e *entity) []string { return e.disks }
func vcpus(e *entity) []string { return e.vcpus }

// The counters the vCenter receiver queries. Counters absent here, such as
// the VM's disk.totalReadLatency.average, return no series, as vCenter does
// for a counter it doesn't collect.
var hostCounters = map[string]counter{
	"net.bytesRx.average":            {base: 800, devices: nics, aggregate: true},
	"net.bytesTx.average":            {base: 500, devices: nics, aggregate: true},
	"net.packetsRx.summation":        {base: 18000, devices: nics, aggregate: true},
	"net.packetsTx.summation":        {base: 11000, devices: nics, aggregate: true},
	"net.usage.average":              {base: 1300, devices: nics, aggregate: true},
	"net.errorsRx.summation":         {base: 2, devices: nics, aggregate: true},
	"net.errorsTx.summation":         {base: 1, devices: nics, aggregate: true},
	"net.droppedRx.summation":        {base: 3, devices: nics, aggregate: true},
	"net.droppedTx.summation":        {base: 1, devices: nics, aggregate: true},
	"disk.read.average":              {base: 1500, devices: disks, aggregate: true},
	"disk.write.average":             {base: 900, devices: disks, aggregate: true},
	"disk.totalReadLatency.average":  {base: 4, devices: disks},
	"disk.totalWriteLatency.average": {base: 6, devices: disks},
	"disk.maxTotalLatency.latest":    {base: 9, devices: disks, aggregate: true},
	"cpu.reservedCapacity.average":   {base: 800},
	"cpu.totalCapacity.average":      {base: 4000},
	"mem.granted.average":            {base: 2.5 * 1024 * 1024},
	"mem.active.average":             {base: 1024 * 1024},
}

var vmCounters = map[string]counter{
	"net.bytesRx.average":                   {base: 150, devices: nics, aggregate: true},
	"net.bytesTx.average":                   {base: 90, devices: nics, aggregate: true},
	"net.packetsRx.summation":               {base: 3400, devices: nics, aggregate: true},
	"net.packetsTx.summation":               {base: 2000, devices: nics, aggregate: true},
	"net.usage.average":                     {base: 240, devices: nics, aggregate: true},
	"net.droppedRx.summation":               {base: 2, devices: nics, aggregate: true},
	"net.droppedTx.summation":               {base: 1, devices: nics, aggregate: true},
	"net.broadcastRx.summation":             {base: 20, devices: nics, aggregate: true},
	"net.broadcastTx.summation":             {base: 2, devices: nics, aggregate: true},
	"net.multicastRx.summation":             {base: 15, devices: nics, aggregate: true},
	"net.multicastTx.summation":             {base: 3, devices: nics, aggregate: true},
	"virtualDisk.read.average":              {base: 300, devices: disks},
	"virtualDisk.write.average":             {base: 450, devices: disks},
	"virtualDisk.totalReadLatency.average":  {base: 3, devices: disks},
	"virtualDisk.totalWriteLatency.average": {base: 5, devices: disks},
	"disk.maxTotalLatency.latest":           {base: 12},
	"cpu.ready.summation":                   {base: 300, devices: vcpus, aggregate: true},
	"cpu.wait.summation":                    {base: 15000, devices: vcpus, aggregate: true},
	"cpu.idle.summation":                    {base: 12000, devices: vcpus, aggregate: true},
}

type entity struct {
	nics, disks, vcpus []string
}

type perfManager struct {
	*simulator.PerformanceManager
	ctx      *simulator.Context
	names    map[int32]string
	entities map[string]*entity
}

func (d *driver) replacePerformanceManager(ref types.ManagedObjectReference) {
	orig := d.ctx.Map.Get(ref).(*simulator.PerformanceManager)
	p := &perfManager{PerformanceManager: orig, ctx: d.ctx, names: map[int32]string{}, entities: map[string]*entity{}}
	for _, c := range orig.PerfCounter {
		p.names[c.Key] = fmt.Sprintf("%s.%s.%s", c.GroupInfo.GetElementDescription().Key, c.NameInfo.GetElementDescription().Key, c.RollupType)
	}
	for _, h := range d.hosts() {
		e := &entity{}
		if h.Config != nil && h.Config.Network != nil {
			for _, pnic := range h.Config.Network.Pnic {
				e.nics = append(e.nics, pnic.Device)
			}
		}
		if h.Config != nil && h.Config.StorageDevice != nil {
			for _, lun := range h.Config.StorageDevice.ScsiLun {
				if l := lun.GetScsiLun(); l.LunType == "disk" {
					e.disks = append(e.disks, l.CanonicalName)
				}
			}
		}
		p.entities[h.Self.Value] = e
	}
	for _, vm := range d.vms() {
		e := &entity{}
		if vm.Config != nil {
			devices := vm.Config.Hardware.Device
			controllers := map[int32]string{}
			for _, dev := range devices {
				switch c := dev.(type) {
				case types.BaseVirtualSCSIController:
					s := c.GetVirtualSCSIController()
					controllers[s.Key] = fmt.Sprintf("scsi%d", s.BusNumber)
				case types.BaseVirtualSATAController:
					s := c.GetVirtualSATAController()
					controllers[s.Key] = fmt.Sprintf("sata%d", s.BusNumber)
				case *types.VirtualNVMEController:
					controllers[c.Key] = fmt.Sprintf("nvme%d", c.BusNumber)
				case *types.VirtualIDEController:
					controllers[c.Key] = fmt.Sprintf("ide%d", c.BusNumber)
				}
			}
			for _, dev := range devices {
				switch v := dev.(type) {
				case types.BaseVirtualEthernetCard:
					e.nics = append(e.nics, fmt.Sprint(v.GetVirtualEthernetCard().Key))
				case *types.VirtualDisk:
					if bus, ok := controllers[v.ControllerKey]; ok && v.UnitNumber != nil {
						e.disks = append(e.disks, fmt.Sprintf("%s:%d", bus, *v.UnitNumber))
					}
				}
			}
			for i := int32(0); i < vm.Config.Hardware.NumCPU; i++ {
				e.vcpus = append(e.vcpus, fmt.Sprint(i))
			}
		}
		p.entities[vm.Self.Value] = e
	}
	d.ctx.Map.Put(p)
}

// QueryPerf answers with generated real-time samples. vcsim's own QueryPerf
// replays one 2018 lab's samples for every entity, returns a single series
// labeled with the requested instance, and returns 0 for counters it has no
// data for, which the SOAP encoder then drops.
func (p *perfManager) QueryPerf(ctx *simulator.Context, req *types.QueryPerf) soap.HasFault {
	body := &methods.QueryPerfBody{Res: new(types.QueryPerfResponse)}
	for _, qs := range req.QuerySpec {
		interval := qs.IntervalId
		if interval <= 0 {
			interval = 20
		}
		n := qs.MaxSample
		if n <= 0 {
			n = 1
		}
		step := time.Duration(interval) * time.Second
		end := time.Now().Truncate(step)

		m := &types.PerfEntityMetric{PerfEntityMetricBase: types.PerfEntityMetricBase{Entity: qs.Entity}}
		for i := n - 1; i >= 0; i-- {
			m.SampleInfo = append(m.SampleInfo, types.PerfSampleInfo{Timestamp: end.Add(-time.Duration(i) * step), Interval: interval})
		}

		var counters map[string]counter
		switch qs.Entity.Type {
		case "HostSystem":
			counters = hostCounters
		case "VirtualMachine":
			if vm, ok := p.ctx.Map.Get(qs.Entity).(*simulator.VirtualMachine); ok && vm.Runtime.PowerState == types.VirtualMachinePowerStatePoweredOn {
				counters = vmCounters
			}
		}
		e := p.entities[qs.Entity.Value]
		if e == nil {
			e = &entity{}
		}

		for _, id := range qs.MetricId {
			name := p.names[id.CounterId]
			c, ok := counters[name]
			if !ok {
				continue
			}
			for _, inst := range c.instances(e, id.Instance) {
				s := &types.PerfMetricIntSeries{PerfMetricSeries: types.PerfMetricSeries{Id: types.PerfMetricId{CounterId: id.CounterId, Instance: inst}}}
				for _, si := range m.SampleInfo {
					s.Value = append(s.Value, c.value(e, qs.Entity.Value, name, inst, si.Timestamp))
				}
				m.Value = append(m.Value, s)
			}
		}
		body.Res.Returnval = append(body.Res.Returnval, m)
	}
	return body
}

// instances returns the instances to report for a requested instance: "*"
// asks for all of them.
func (c counter) instances(e *entity, requested string) []string {
	var all []string
	if c.devices == nil || c.aggregate {
		all = append(all, "")
	}
	if c.devices != nil {
		all = append(all, c.devices(e)...)
	}
	if requested == "*" {
		return all
	}
	for _, i := range all {
		if i == requested {
			return []string{i}
		}
	}
	return nil
}

func (c counter) value(e *entity, ref, name, inst string, t time.Time) int64 {
	if inst != "" || c.devices == nil {
		return int64(math.Round(wave(ref+"/"+name+"/"+inst, t, c.base, 0.6)))
	}
	var total int64
	for _, dev := range c.devices(e) {
		v := c.value(e, ref, name, dev, t)
		if strings.HasSuffix(name, ".latest") {
			total = max(total, v)
		} else {
			total += v
		}
	}
	return total
}
