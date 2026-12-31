//go:build !linux

package dns

import D "github.com/miekg/dns"

func decoratePackets(reader D.Reader) D.Reader {
	return reader
}
