package fakeip

import (
	"net/netip"
	"testing"

	"github.com/metacubex/mihomo/component/trie"
	C "github.com/metacubex/mihomo/constant"

	"github.com/stretchr/testify/assert"
)

func TestSkipper_BlackList(t *testing.T) {
	var builder trie.DomainSetBuilder
	assert.NoError(t, builder.Insert("example.com"))
	assert.False(t, builder.IsEmpty())
	skipper := &Skipper{
		Host: []C.DomainMatcher{builder.Build()},
	}
	assert.True(t, skipper.ShouldSkipped("example.com", netip.Addr{}))
	assert.False(t, skipper.ShouldSkipped("foo.com", netip.Addr{}))
	assert.False(t, skipper.shouldSkipped("baz.com"))
}

func TestSkipper_WhiteList(t *testing.T) {
	var builder trie.DomainSetBuilder
	assert.NoError(t, builder.Insert("example.com"))
	assert.False(t, builder.IsEmpty())
	skipper := &Skipper{
		Host: []C.DomainMatcher{builder.Build()},
		Mode: C.FilterWhiteList,
	}
	assert.False(t, skipper.ShouldSkipped("example.com", netip.Addr{}))
	assert.True(t, skipper.ShouldSkipped("foo.com", netip.Addr{}))
	assert.True(t, skipper.ShouldSkipped("baz.com", netip.Addr{}))
}
