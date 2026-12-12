package app

import "fmt"

// TrafficStats holds lock-free live counters across all active and historical flows.
type TrafficStats struct {
	ActiveFlows      int
	TotalConnections int64
	RxBytes          int64
	TxBytes          int64
}

// Stats returns a lock-free snapshot of live traffic telemetry.
func (s *Service) Stats() TrafficStats {
	return TrafficStats{
		ActiveFlows:      int(s.activeFlows.Load()),
		TotalConnections: s.totalConns.Load(),
		RxBytes:          s.rxBytes.Load(),
		TxBytes:          s.txBytes.Load(),
	}
}

// FormatBytes formats a byte count into a compact human-readable string for tabular UI display.
func FormatBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	val := float64(n) / unit
	idx := 0
	for val >= unit && idx < len(units)-1 {
		val /= unit
		idx++
	}
	if idx >= 2 {
		return fmt.Sprintf("%.2f %s", val, units[idx])
	}
	return fmt.Sprintf("%.1f %s", val, units[idx])
}
