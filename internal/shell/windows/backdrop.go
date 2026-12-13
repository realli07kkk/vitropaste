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

// blurSigma 控制窗后模糊半径。高 DPI 下收紧上限，保证文字不可辨认的同时保留网页色块与层次。
func blurSigma(dpi float32) float32 {
	if dpi <= 0 {
		dpi = 1
	}
	return min(max(18*dpi, 16), 44)
}

// vibrancyMatrix 将模糊提鲜后的背景线性压缩映射到高/低亮度安全区（与 macOS Vibrancy 同源），
// 浅色模式在纯白背景上保留顶部余量避免封顶过曝，同时守住黑底正文对比度。Alpha 固定为 1，避免模糊层后方透出原文。
func vibrancyMatrix(dark bool) [20]float32 {
	if dark {
		return [20]float32{
			0.46, 0, 0, 0,
			0, 0.46, 0, 0,
			0, 0, 0.46, 0,
			0, 0, 0, 0,
			0.04, 0.045, 0.06, 1,
		}
	}
	return [20]float32{
		0.48, 0, 0, 0,
		0, 0.48, 0, 0,
		0, 0, 0.48, 0,
		0, 0, 0, 0,
		0.41, 0.42, 0.435, 1,
	}
}
