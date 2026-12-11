package hetzneracct

import (
	"net"
	"strconv"
)

func formatID(id int64) string {
	return strconv.FormatInt(id, 10)
}

func ipNetsToStrings(nets []net.IPNet) []string {
	if len(nets) == 0 {
		return nil
	}
	out := make([]string, 0, len(nets))
	for _, n := range nets {
		out = append(out, n.String())
	}
	return out
}
