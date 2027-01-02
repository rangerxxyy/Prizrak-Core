//go:build fakeip_audit && windows

package dns

import (
	"syscall"
	"time"
	"unsafe"
)

var auditNow = func() func() time.Duration {
	lib := syscall.NewLazyDLL("kernel32.dll")
	read := func(p *syscall.LazyProc) int64 {
		var v int64
		if ok, _, err := p.Call(uintptr(unsafe.Pointer(&v))); ok == 0 {
			panic(err)
		}
		return v
	}
	freq := read(lib.NewProc("QueryPerformanceFrequency"))
	counter := lib.NewProc("QueryPerformanceCounter")
	start := read(counter)
	return func() time.Duration {
		ticks := read(counter) - start
		return time.Duration(ticks/freq)*time.Second + time.Duration(ticks%freq)*time.Second/time.Duration(freq)
	}
}()
