package termtext

import "fmt"

// Bytes formats a size in binary units.
func Bytes[T int64 | uint64](n T) string {
	if n < 0 {
		return "--"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func Rate(n int64) string {
	if n < 0 {
		return "--"
	}
	return Bytes(n) + "/s"
}
