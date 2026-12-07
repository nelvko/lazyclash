package tun

import (
	"context"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

type tcpProbeResult string

const (
	tcpProbeFailed tcpProbeResult = "failed"
	tcpProbeUFW    tcpProbeResult = "ufw"
)

// ProbeTCP records an advisory result for this invocation after Mihomo is ready.
// A failed probe does not change the service startup result.
func (t Lifecycle) ProbeTCP(ctx context.Context, pid int) {
	invocation, err := t.invocationID()
	if err != nil || !t.Enabled {
		return
	}
	claim, _, err := t.claim()
	if err != nil || !claim.Ready || !t.owns(claim, invocation) {
		return
	}
	result := probeTCP(ctx, claim.Resources.Device, claim.IfIndex, pid)
	if claim.TCPProbe == result || ctx.Err() != nil {
		return
	}

	unlock, err := t.lock(ctx)
	if err != nil {
		return
	}
	defer unlock()
	current, old, err := t.claim()
	if err != nil || !current.Ready || !t.owns(current, invocation) || current.IfIndex != claim.IfIndex {
		return
	}
	current.TCPProbe = result
	_ = t.save(current, old)
}

func (t Lifecycle) TCPWarning() error {
	if !t.Enabled {
		return nil
	}
	claim, _, err := t.claim()
	if err != nil || !claim.Ready || !t.ownsInstallation(claim) {
		return nil
	}
	switch claim.TCPProbe {
	case tcpProbeUFW:
		return diagnostic.New("diagnostic.tun.ufwBlocked", "TUN is on. UFW blocked local TCP on %s at startup. Review the UFW input rules for this interface.", claim.Resources.Device)
	case tcpProbeFailed:
		return diagnostic.New("diagnostic.tun.tcpProbeFailed", "TUN is on. The local TCP probe on %s failed at startup. Check the host firewall for this interface.", claim.Resources.Device)
	}
	return nil
}

func hasUFWBlock(log, device, peer, local string, ports map[string]bool) bool {
	for line := range strings.SplitSeq(log, "\n") {
		if !strings.Contains(line, "[UFW BLOCK]") {
			continue
		}
		fields := strings.Fields(line)
		if !slices.Contains(fields, "IN="+device) || !slices.Contains(fields, "OUT=") ||
			!slices.Contains(fields, "SRC="+peer) || !slices.Contains(fields, "DST="+local) ||
			!slices.Contains(fields, "PROTO=TCP") || !slices.Contains(fields, "SYN") {
			continue
		}
		for _, field := range fields {
			if port, ok := strings.CutPrefix(field, "DPT="); ok && ports[port] {
				return true
			}
		}
	}
	return false
}
