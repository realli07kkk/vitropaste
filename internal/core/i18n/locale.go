package i18n

type Language string

const (
	Chinese Language = "zh-CN"
	English Language = "en-US"
)

func (l Language) Text(zh, en string) string {
	if l == English {
		return en
	}
	return zh
}
