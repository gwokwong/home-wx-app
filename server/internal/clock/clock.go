// Package clock 提供全站统一的业务时间能力：时区固定 Asia/Shanghai（TDD 2.4），
// 时间戳一律为毫秒，日期为 YYYY-MM-DD，时间为 HH:mm。
package clock

import (
	"crypto/rand"
	"errors"
	"fmt"
	"time"
)

// 日期与时间格式
const (
	DateLayout = "2006-01-02"
	TimeLayout = "15:04"
)

// Loc 业务时区；Init 之前退化为进程本地时区。
var Loc = time.Local

// Init 加载 Asia/Shanghai。main 中导入 _ "time/tzdata" 以保证在无系统时区库的环境也可用。
func Init() error {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return fmt.Errorf("加载时区 Asia/Shanghai 失败: %w", err)
	}
	Loc = loc
	return nil
}

// Now 当前业务时区时间。
func Now() time.Time { return time.Now().In(Loc) }

// NowMS 当前毫秒时间戳。
func NowMS() int64 { return time.Now().UnixMilli() }

// Today 业务时区的当日日期。
func Today() string { return Now().Format(DateLayout) }

// ParseDate 解析 YYYY-MM-DD（业务时区的 0 点）。
func ParseDate(s string) (time.Time, error) {
	t, err := time.ParseInLocation(DateLayout, s, Loc)
	if err != nil {
		return time.Time{}, errors.New("日期格式应为 YYYY-MM-DD")
	}
	return t, nil
}

// DateStr 时间转业务日期字符串。
func DateStr(t time.Time) string { return t.In(Loc).Format(DateLayout) }

// DateMS 某业务日期 0 点的毫秒时间戳。
func DateMS(date string) (int64, error) {
	t, err := ParseDate(date)
	if err != nil {
		return 0, err
	}
	return t.UnixMilli(), nil
}

// EndOfDateMS 某业务日期次日 0 点的毫秒时间戳（即当天的开区间上界）。
func EndOfDateMS(date string) (int64, error) {
	t, err := ParseDate(date)
	if err != nil {
		return 0, err
	}
	return t.AddDate(0, 0, 1).UnixMilli(), nil
}

// ValidateTime 校验 HH:mm。
func ValidateTime(hhmm string) error {
	if _, err := time.ParseInLocation(TimeLayout, hhmm, time.UTC); err != nil {
		return errors.New("时间格式应为 HH:mm")
	}
	return nil
}

// DueAt 某业务日期 HH:mm 的毫秒时间戳。
func DueAt(date, hhmm string) (int64, error) {
	t, err := time.ParseInLocation(DateLayout+" "+TimeLayout, date+" "+hhmm, Loc)
	if err != nil {
		return 0, errors.New("日期或时间格式不正确")
	}
	return t.UnixMilli(), nil
}

// AddDays 日期加减天数。
func AddDays(date string, n int) string {
	t, err := ParseDate(date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, n).Format(DateLayout)
}

// ISOWeekday ISO 星期：1=周一 … 7=周日。
func ISOWeekday(t time.Time) int {
	d := int(t.Weekday())
	if d == 0 {
		return 7
	}
	return d
}

// Weekday 业务日期对应的 ISO 星期（1=周一 … 7=周日）。
func Weekday(date string) (int, error) {
	t, err := ParseDate(date)
	if err != nil {
		return 0, err
	}
	return ISOWeekday(t), nil
}

// DayNumber 日期的天序号（两个 DayNumber 相减即为相差天数，不受时区/夏令时影响）。
func DayNumber(t time.Time) int64 {
	d := t.In(Loc)
	utc := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	return utc.Unix() / 86400
}

// UUID 生成 UUID v4（36 字符）。
func UUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// RandomDigits 生成 n 位数字验证码（密码学随机）。
func RandomDigits(n int) string {
	const digits = "0123456789"
	out := make([]byte, n)
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	for i := range out {
		out[i] = digits[int(buf[i])%10]
	}
	return string(out)
}

// ShortID 取 openid 末 4 位，用于生成默认称呼。
func ShortID(openid string) string {
	if len(openid) > 4 {
		return openid[len(openid)-4:]
	}
	return openid
}
