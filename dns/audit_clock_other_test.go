//go:build fakeip_audit && !windows

package dns

import "time"

var auditStart = time.Now()

func auditNow() time.Duration { return time.Since(auditStart) }
