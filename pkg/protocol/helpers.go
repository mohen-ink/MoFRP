package protocol

import (
	"fmt"
	"strconv"
	"strings"
)

// FormatClientUserKey returns the frp User identifier for a client ("c_<clientID>").
func FormatClientUserKey(clientID uint) string {
	return fmt.Sprintf("c_%d", clientID)
}

// ParseClientUserKey extracts the clientID from "c_<clientID>".
func ParseClientUserKey(userKey string) (uint, bool) {
	if !strings.HasPrefix(userKey, "c_") {
		return 0, false
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(userKey, "c_"), 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}

// FormatTunnelProxyName returns the base frp proxy name ("t_<tunnelID>").
func FormatTunnelProxyName(tunnelID uint) string {
	return fmt.Sprintf("t_%d", tunnelID)
}

// StripUserPrefix removes "<user>." from frps full proxy names like "c_1.t_5" -> "t_5".
func StripUserPrefix(fullProxyName string) string {
	if idx := strings.IndexByte(fullProxyName, '.'); idx >= 0 && idx+1 < len(fullProxyName) {
		return fullProxyName[idx+1:]
	}
	return fullProxyName
}

// MbpsToFrpBandwidth converts integer Mbps (megabits/sec) to frp BandwidthQuantity string (KB/s).
// 1 Mbps = 128 KB/s in frp's binary/decimal convention (125 KB/s decimal; we use 128KB for generous rounding).
func MbpsToFrpBandwidth(mbps int) string {
	if mbps <= 0 {
		return ""
	}
	kb := mbps * 128
	if kb%1024 == 0 {
		return fmt.Sprintf("%dMB", kb/1024)
	}
	return fmt.Sprintf("%dKB", kb)
}
