package windows

import "time"

const (
	materialVibrancy = "vibrancy"
	materialBlur     = "blur"
	materialSolid    = "solid"
)

// 只在重显时重试，系统主动禁止透明时不创建实时材质。
type backdropRetry struct {
	next     time.Time
	attempts int
}

func (r *backdropRetry) reset() { *r = backdropRetry{} }
func (r *backdropRetry) allow(now time.Time, mode, policy string) bool {
	if policy != "" || mode == materialVibrancy || r.attempts >= 3 || now.Before(r.next) {
		return false
	}
	r.attempts++
	return true
}
func (r *backdropRetry) finish(now time.Time, mode, policy string) {
	if mode == materialVibrancy || policy != "" {
		r.reset()
		return
	}
	r.next = now.Add(30 * time.Second)
}

type edgeBand struct{ width, scale float32 }

var edgeBands = [2]edgeBand{{8, 1.02}, {3, 1.08}}

func (b edgeBand) inset(dpi float32) float32 { return b.width * dpi / b.scale }
