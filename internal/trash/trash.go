// Package trash moves one file to the system trash without authorizing
// permanent deletion. A successful Move returns the system's destination.
package trash

import "errors"

// ErrUnsupported is reserved for a volume that explicitly rejects recycling.
// Cancellation, uncertain outcomes and access errors must not use it.
var ErrUnsupported = errors.New("目标盘不支持系统回收")
