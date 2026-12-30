package resolver

import (
	"context"
	"net/netip"
)

type Client struct {
	Source      netip.AddrPort
	Destination netip.AddrPort
	UDP         bool
	DSCP        uint8
}

type clientKey struct{}

func WithClient(ctx context.Context, client Client) context.Context {
	client.Source = normalize(client.Source)
	client.Destination = normalize(client.Destination)
	return context.WithValue(ctx, clientKey{}, client)
}

func ClientFrom(ctx context.Context) Client {
	client, _ := ctx.Value(clientKey{}).(Client)
	return client
}

func normalize(address netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(address.Addr().Unmap().WithZone(""), address.Port())
}

func WithSourceAddress(ctx context.Context, address string) context.Context {
	source, _ := netip.ParseAddrPort(address)
	return WithClient(ctx, Client{Source: source})
}
