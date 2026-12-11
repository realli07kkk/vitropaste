package clipboard

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// 只匹配有明确格式的凭据，避免把普通长文本当成密钥。
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----`),
	regexp.MustCompile(`(?i)\b(?:gh[pousr]_[a-z0-9_]{36,}|github_pat_[a-z0-9_]{40,}|sk-[a-z0-9_-]{32,}|xox[baprs]-[a-z0-9-]{20,}|(?:api|access|refresh|secret)[_-]?token_[a-z0-9_-]{24,})\b`),
	regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`),
	regexp.MustCompile(`(?i)\b(?:api[_-]?key|secret[_-]?key|client[_-]?secret|access[_-]?token|refresh[_-]?token|auth[_-]?token|bearer)\b['"]?\s*[:=]\s*['"]?[a-z0-9][a-z0-9._~+/=-]{23,}`),
}

func ContainsSecret(text string) bool {
	for _, pattern := range secretPatterns {
		if pattern.MatchString(text) {
			return true
		}
	}
	return false
}

var (
	urlPattern    = regexp.MustCompile(`(?i)^(?:(?:https?|ftp|file)://\S+|www\.\S+\.\S+)$`)
	emailPattern  = regexp.MustCompile(`^[A-Za-z0-9._%+\-一-龥]+@[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)+$`)
	hexColor      = regexp.MustCompile(`(?i)^#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$`)
	colorFunction = regexp.MustCompile(`(?i)^(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color(?:-mix)?|(?:repeating-)?(?:linear|radial|conic)-gradient)\(.+\)$`)
)

// SemanticKind 保留富文本的存储格式，同时为展示和外部动作识别纯文本类型。
func SemanticKind(stored, plain string) string {
	if stored == "" || stored == "html" || stored == "rtf" {
		if kind := DetectTextKind(plain); kind != "" {
			return kind
		}
	}
	return stored
}

// IsLink 判断整段纯文本是否为单个网址。
func IsLink(text string) bool { return urlPattern.MatchString(strings.TrimSpace(text)) }

func DetectTextKind(text string) string {
	text = strings.TrimSpace(text)
	switch {
	case urlPattern.MatchString(text):
		return "url"
	case emailPattern.MatchString(text):
		return "email"
	case hexColor.MatchString(text) || isColorFunction(text):
		return "color"
	case filepath.IsAbs(text) && !NetworkPath(text):
		if _, err := os.Stat(text); err == nil {
			return "path"
		}
	}
	return ""
}

// NetworkPath 检查 Windows 分隔符的所有组合，避免自动探测网络共享。
func NetworkPath(text string) bool {
	return len(text) >= 2 && strings.ContainsRune(`/\`, rune(text[0])) && strings.ContainsRune(`/\`, rune(text[1]))
}

func isColorFunction(text string) bool {
	if !colorFunction.MatchString(text) || strings.ContainsAny(text, `;<>\'"@!`) || strings.Contains(text, "/*") {
		return false
	}
	lower := strings.ToLower(text)
	for _, part := range []string{"url(", "expression(", "javascript:", "@import"} {
		if strings.Contains(lower, part) {
			return false
		}
	}
	depth := 0
	for _, r := range text {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}
