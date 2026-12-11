//go:build vitropaste_hardened

package storage

import (
	"github.com/ncruces/go-sqlite3"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

func init() {
	// 该版本的 WASM 编译器使用 mprotect(RX)。加固版使用解释器，
	// 保留驱动原有的内存上限，无需为整个应用放宽可执行页签名检查。
	sqlite3.RuntimeConfig = wazero.NewRuntimeConfigInterpreter().
		WithMemoryLimitPages(4096).
		WithCoreFeatures(api.CoreFeaturesV2)
}
