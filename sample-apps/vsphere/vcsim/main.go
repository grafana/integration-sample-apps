// Command vcsim runs govmomi's vCenter simulator with performance data and
// quick stats that change over time.
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"log"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/vmware/govmomi/simulator"
)

func main() {
	model := simulator.VPX()

	listen := flag.String("l", "127.0.0.1:8989", "Listen address")
	user := flag.String("username", "", "Login username (any username allowed by default)")
	pass := flag.String("password", "", "Login password (any password allowed by default)")
	flag.IntVar(&model.Cluster, "cluster", model.Cluster, "Number of clusters")
	flag.IntVar(&model.ClusterHost, "host", model.ClusterHost, "Number of hosts per cluster")
	flag.IntVar(&model.Host, "standalone-host", model.Host, "Number of standalone hosts")
	flag.IntVar(&model.Pool, "pool", model.Pool, "Number of resource pools per compute resource")
	flag.IntVar(&model.Machine, "vm", model.Machine, "Number of virtual machines per resource pool")
	flag.IntVar(&model.Datastore, "ds", model.Datastore, "Number of local datastores")
	syslogAddr := flag.String("syslog", "", "Forward vCenter logs to this TCP syslog address")
	flag.Parse()

	if err := model.Create(); err != nil {
		log.Fatal(err)
	}
	defer model.Remove()

	model.Service.RegisterEndpoints = true
	model.Service.Listen = &url.URL{Host: *listen}
	if *user != "" || *pass != "" {
		model.Service.Listen.User = url.UserPassword(*user, *pass)
	}
	model.Service.TLS = new(tls.Config)

	ctx := &simulator.Context{Context: context.Background(), Map: model.Service.Context.Map}
	d := newDriver(ctx)
	d.resizeVMs()
	d.fixComputeResources()
	d.replacePerformanceManager(*model.ServiceContent.PerfManager)
	d.updateQuickStats(time.Now())

	s := model.Service.NewServer()
	defer s.Close()
	log.Printf("listening on %s", *listen)

	if *syslogAddr != "" {
		go forwardLogs(*syslogAddr)
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	for {
		select {
		case now := <-ticker.C:
			d.updateQuickStats(now)
		case <-stop:
			return
		}
	}
}
