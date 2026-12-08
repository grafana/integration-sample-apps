package main

import (
	"hash/fnv"
	"math"
	"math/rand/v2"
	"time"

	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

// vcsim's default VM, 32 MB with one vCPU, leaves no room for memory usage
// to vary.
const (
	vmMemoryMB = 1024
	vmNumCPU   = 2
)

type driver struct {
	ctx   *simulator.Context
	start time.Time
}

func newDriver(ctx *simulator.Context) *driver {
	return &driver{ctx: ctx, start: time.Now()}
}

// wave returns a value that drifts around base by up to amp (a fraction of
// base) over a period of 10 to 20 minutes, with a little noise. The key picks
// the phase and period, so every entity, counter and device moves on its own.
func wave(key string, t time.Time, base, amp float64) float64 {
	h := fnv.New64a()
	h.Write([]byte(key))
	sum := h.Sum64()
	phase := float64(sum%1000) / 1000 * 2 * math.Pi
	period := time.Duration(600+sum%600) * time.Second
	x := 2 * math.Pi * float64(t.UnixNano()%int64(period)) / float64(period)
	v := base * (1 + amp*math.Sin(x+phase) + 0.05*(rand.Float64()*2-1))
	return math.Max(v, 0)
}

func (d *driver) vms() []*simulator.VirtualMachine {
	var vms []*simulator.VirtualMachine
	for _, e := range d.ctx.Map.All("VirtualMachine") {
		vms = append(vms, e.(*simulator.VirtualMachine))
	}
	return vms
}

func (d *driver) hosts() []*simulator.HostSystem {
	var hosts []*simulator.HostSystem
	for _, e := range d.ctx.Map.All("HostSystem") {
		hosts = append(hosts, e.(*simulator.HostSystem))
	}
	return hosts
}

func (d *driver) resizeVMs() {
	for _, vm := range d.vms() {
		d.ctx.Map.WithLock(d.ctx, vm, func() {
			if vm.Config == nil || vm.Config.Template {
				return
			}
			vm.Config.Hardware.MemoryMB = vmMemoryMB
			vm.Config.Hardware.NumCPU = vmNumCPU
			vm.Summary.Config.MemorySizeMB = vmMemoryMB
			vm.Summary.Config.NumCpu = vmNumCPU
		})
	}
}

// fixComputeResources sets each cluster's and standalone host's capacity to
// the sum of its hosts. vcsim adds one core's MHz per host and adds bytes to
// effectiveMemory, which the API defines in MB.
func (d *driver) fixComputeResources() {
	for _, kind := range []string{"ClusterComputeResource", "ComputeResource"} {
		for _, e := range d.ctx.Map.All(kind) {
			var hostRefs []types.ManagedObjectReference
			var summary *types.ComputeResourceSummary
			switch cr := e.(type) {
			case *simulator.ClusterComputeResource:
				hostRefs = cr.Host
				summary = cr.Summary.GetComputeResourceSummary()
			case *mo.ComputeResource:
				hostRefs = cr.Host
				summary = cr.Summary.GetComputeResourceSummary()
			default:
				continue
			}
			var cpu int32
			var mem int64
			for _, ref := range hostRefs {
				h := d.ctx.Map.Get(ref).(*simulator.HostSystem)
				hw := h.Summary.Hardware
				cpu += int32(hw.NumCpuCores) * hw.CpuMhz
				mem += hw.MemorySize
			}
			d.ctx.Map.WithLock(d.ctx, e, func() {
				summary.TotalCpu = cpu
				summary.TotalMemory = mem
				summary.EffectiveCpu = cpu * 9 / 10
				summary.EffectiveMemory = mem * 9 / 10 >> 20
			})
		}
	}
}

func (d *driver) updateQuickStats(now time.Time) {
	uptime := int32(now.Sub(d.start).Seconds()) + 86400

	vmCPU := map[string]int32{}
	vmMem := map[string]int32{}
	for i, vm := range d.vms() {
		d.ctx.Map.WithLock(d.ctx, vm, func() {
			if vm.Config == nil || vm.Config.Template || vm.Runtime.PowerState != types.VirtualMachinePowerStatePoweredOn {
				return
			}
			id := vm.Self.Value
			mhz := int32(2000)
			if vm.Runtime.Host != nil {
				if h, ok := d.ctx.Map.Get(*vm.Runtime.Host).(*simulator.HostSystem); ok && h.Summary.Hardware != nil {
					mhz = h.Summary.Hardware.CpuMhz
				}
			}
			memMB := float64(vm.Summary.Config.MemorySizeMB)
			cpu := int32(float64(vm.Summary.Config.NumCpu*mhz) * math.Min(wave(id+"/cpu", now, 0.35, 0.7), 1))
			guest := int32(memMB * math.Min(wave(id+"/guestmem", now, 0.45, 0.5), 1))
			hostMem := int32(memMB * math.Min(wave(id+"/hostmem", now, 0.7, 0.2), 1))

			qs := &vm.Summary.QuickStats
			qs.OverallCpuUsage = cpu
			qs.OverallCpuDemand = cpu
			qs.OverallCpuReadiness = int32(math.Round(wave(id+"/ready", now, 2, 0.8)))
			qs.GuestMemoryUsage = guest
			qs.ActiveMemory = guest
			qs.HostMemoryUsage = hostMem
			qs.GrantedMemory = int32(memMB)
			qs.PrivateMemory = hostMem * 9 / 10
			qs.SharedMemory = hostMem / 10
			qs.ConsumedOverheadMemory = 30
			qs.UptimeSeconds = uptime
			// Every third VM is under memory pressure, so the ballooned and
			// swapped memory panels have something to show.
			if i%3 == 0 {
				qs.BalloonedMemory = int32(wave(id+"/balloon", now, 96, 0.5))
				qs.SwappedMemory = int32(wave(id+"/swap", now, 24, 0.5))
			}
			vmCPU[id] = cpu
			vmMem[id] = hostMem
		})
	}

	for _, h := range d.hosts() {
		d.ctx.Map.WithLock(d.ctx, h, func() {
			id := h.Self.Value
			cpu := int32(wave(id+"/cpu", now, 150, 0.5))
			mem := int32(wave(id+"/mem", now, 900, 0.1))
			for _, ref := range h.Vm {
				cpu += vmCPU[ref.Value]
				mem += vmMem[ref.Value]
			}
			h.Summary.QuickStats.OverallCpuUsage = cpu
			h.Summary.QuickStats.OverallMemoryUsage = mem
			h.Summary.QuickStats.Uptime = uptime
		})
	}

	for _, e := range d.ctx.Map.All("ResourcePool") {
		rp, ok := e.(*simulator.ResourcePool)
		if !ok {
			continue
		}
		qs := d.poolQuickStats(rp.Self)
		d.ctx.Map.WithLock(d.ctx, rp, func() {
			rp.Summary.GetResourcePoolSummary().QuickStats = qs
		})
	}
}

// poolQuickStats sums the quick stats of the VMs in a resource pool and its
// child pools, as vCenter does.
func (d *driver) poolQuickStats(ref types.ManagedObjectReference) *types.ResourcePoolQuickStats {
	qs := new(types.ResourcePoolQuickStats)
	rp, ok := d.ctx.Map.Get(ref).(*simulator.ResourcePool)
	if !ok {
		return qs
	}
	for _, vmRef := range rp.Vm {
		vm, ok := d.ctx.Map.Get(vmRef).(*simulator.VirtualMachine)
		if !ok {
			continue
		}
		v := vm.Summary.QuickStats
		qs.OverallCpuUsage += int64(v.OverallCpuUsage)
		qs.OverallCpuDemand += int64(v.OverallCpuDemand)
		qs.GuestMemoryUsage += int64(v.GuestMemoryUsage)
		qs.HostMemoryUsage += int64(v.HostMemoryUsage)
		qs.PrivateMemory += int64(v.PrivateMemory)
		qs.SharedMemory += int64(v.SharedMemory)
		qs.SwappedMemory += int64(v.SwappedMemory)
		qs.BalloonedMemory += int64(v.BalloonedMemory)
		qs.OverheadMemory += int64(v.ConsumedOverheadMemory)
		qs.ConsumedOverheadMemory += int64(v.ConsumedOverheadMemory)
	}
	for _, child := range rp.ResourcePool.ResourcePool {
		c := d.poolQuickStats(child)
		qs.OverallCpuUsage += c.OverallCpuUsage
		qs.OverallCpuDemand += c.OverallCpuDemand
		qs.GuestMemoryUsage += c.GuestMemoryUsage
		qs.HostMemoryUsage += c.HostMemoryUsage
		qs.PrivateMemory += c.PrivateMemory
		qs.SharedMemory += c.SharedMemory
		qs.SwappedMemory += c.SwappedMemory
		qs.BalloonedMemory += c.BalloonedMemory
		qs.OverheadMemory += c.OverheadMemory
		qs.ConsumedOverheadMemory += c.ConsumedOverheadMemory
	}
	return qs
}
