package main

import (
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"time"
)

const syslogHostname = "vcenter.sample.local"

// logLine writes the message body of one log type at a level, in the format
// that service writes to its log file on the appliance.
type logLine func(t time.Time, level string) string

type logType struct {
	tag    string
	levels []string
	lines  []logLine
}

func opID() string {
	return fmt.Sprintf("%08x", rand.Uint32())
}

func vpxdTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

var logTypes = []logType{
	{
		tag:    "vpxd-main",
		levels: []string{"verbose", "info", "info", "info", "warning", "error"},
		lines: []logLine{
			func(t time.Time, level string) string {
				return fmt.Sprintf("%s %s vpxd[07211] [Originator@6876 sub=vpxLro opID=%s] [VpxLRO] -- FINISH lro-%d",
					vpxdTime(t), level, opID(), rand.IntN(900000)+100000)
			},
			func(t time.Time, level string) string {
				return fmt.Sprintf("%s %s vpxd[07226] [Originator@6876 sub=InvtHostCnx opID=%s] Host sync for host-%d took %d ms",
					vpxdTime(t), level, opID(), rand.IntN(7)+21, rand.IntN(400)+20)
			},
		},
	},
	{
		tag:    "vpxd-svcs-main",
		levels: []string{"DEBUG", "INFO", "INFO", "INFO", "WARN", "ERROR"},
		lines: []logLine{
			func(t time.Time, level string) string {
				return fmt.Sprintf("%s [tomcat-exec-%d [] %-5s com.vmware.cis.server.authentication.impl.MoSessionManager  opId=%s] Session renewed for user VSPHERE.LOCAL\\vpxd-extension",
					vpxdTime(t), rand.IntN(20)+1, level, opID())
			},
			func(t time.Time, level string) string {
				return fmt.Sprintf("%s [pool-4-thread-%d [] %-5s com.vmware.cis.tagging.impl.TaggingCache  opId=] Cache refresh took %d ms",
					vpxdTime(t), rand.IntN(4)+1, level, rand.IntN(5000)+100)
			},
		},
	},
	{
		tag:    "applmgmt",
		levels: []string{"DEBUG", "INFO", "INFO", "INFO", "WARNING", "ERROR"},
		lines: []logLine{
			// vCenter 7 and 8
			func(t time.Time, level string) string {
				return fmt.Sprintf("%s [%d]%s:vmware.vherd.transport.authentication_manager:Session validated for root",
					t.UTC().Format("2006-01-02T15:04:05.000"), 10492, level)
			},
			// vCenter 9.1
			func(t time.Time, level string) string {
				return fmt.Sprintf(`%s %s applmgmt %d [vc@4413 tid="0x%x" module="health" funcName="get_status" lineNum="%d"] Health status is green`,
					vpxdTime(t), level, 10492, rand.Uint32(), rand.IntN(400)+1)
			},
		},
	},
	{
		tag:    "analytics",
		levels: []string{"DEBUG", "INFO", "INFO", "INFO", "WARN", "ERROR"},
		lines: []logLine{
			func(t time.Time, level string) string {
				return fmt.Sprintf("%s data-app-collector-vsphere.adc  %-5s ph.phservice.collector.scheduler.DefaultCollectorLoop Collection finished in %d ms",
					vpxdTime(t), level, rand.IntN(3000)+200)
			},
			func(t time.Time, level string) string {
				return fmt.Sprintf("%s phStageLogDrainerTaskExecutor-1  %-5s vmware.ph.upload.rest.ProxyAwareHttpExecutor Upload attempt %d of 3 finished",
					vpxdTime(t), level, rand.IntN(3)+1)
			},
		},
	},
}

// syslogMessage builds an RFC 5424 message as vCenter forwards it, with
// rsyslog's RSYSLOG_SyslogProtocol23Format template.
func syslogMessage(t time.Time, tag, body string) string {
	// Facility local0, severity informational, as vCenter sets on its log file inputs.
	return fmt.Sprintf("<134>1 %s %s %s - - - %s\n",
		t.UTC().Format("2006-01-02T15:04:05.000000+00:00"), syslogHostname, tag, body)
}

func forwardLogs(addr string) {
	var conn net.Conn
	for {
		time.Sleep(time.Duration(1000+rand.IntN(3000)) * time.Millisecond)
		if conn == nil {
			c, err := net.DialTimeout("tcp", addr, 5*time.Second)
			if err != nil {
				log.Printf("syslog: %v", err)
				continue
			}
			conn = c
		}
		lt := logTypes[rand.IntN(len(logTypes))]
		now := time.Now()
		body := lt.lines[rand.IntN(len(lt.lines))](now, lt.levels[rand.IntN(len(lt.levels))])
		if _, err := conn.Write([]byte(syslogMessage(now, lt.tag, body))); err != nil {
			log.Printf("syslog: %v", err)
			conn.Close()
			conn = nil
		}
	}
}
