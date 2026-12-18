package dataspec

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func parseTime(raw, format string, loc *time.Location) (int64, error) {
	var t time.Time
	var err error
	switch format {
	case "unix_s", "unix_ms":
		digits := raw
		if format == "unix_s" {
			// 挪动小数点后一次性做有符号转换，避免浮点误差和秒乘千溢出。
			sec, frac, hasDot := strings.Cut(raw, ".")
			if sec == "" || sec == "-" || sec == "+" || hasDot && frac == "" ||
				len(frac) > 3 || strings.Trim(frac, "0123456789") != "" {
				return 0, fmt.Errorf("Unix 秒 %.80q 应为整数或最多三位小数", raw)
			}
			digits = sec + (frac + "000")[:3]
		}
		ms, err := strconv.ParseInt(digits, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("时间 %.80q 不符合 %s 格式或数值溢出", raw, format)
		}
		t = time.UnixMilli(ms)
	case "local":
		wall := strings.Replace(raw, "T", " ", 1)
		t, err = time.ParseInLocation(time.DateTime, wall, loc)
		// 夏令时跳过的本地时刻会被 Go 自动调整，必须回查原值。
		if err != nil || !strings.HasPrefix(wall, t.Format(time.DateTime)) {
			return 0, fmt.Errorf("时区 %s 下的本地时间 %.80q 无效，需要 年-月-日 时:分:秒", loc, raw)
		}
	case "rfc3339":
		t, err = time.Parse(time.RFC3339, raw)
		// time.Parse 兼容 +24:00、+01:60 等越界偏移。
		n := len(raw)
		if err != nil || raw[n-1] != 'Z' && (raw[n-5:n-3] > "23" || raw[n-2:] > "59") {
			return 0, fmt.Errorf("时间 %.80q 需要带时区的 RFC3339 格式", raw)
		}
	default:
		return 0, fmt.Errorf("不支持的时间格式 %q", format)
	}
	if year := t.UTC().Year(); year < 1 || year > 9999 {
		return 0, fmt.Errorf("时间 %.80q 超出 UTC 公元 0001 至 9999 年范围", raw)
	}
	return t.UnixMilli(), nil
}
