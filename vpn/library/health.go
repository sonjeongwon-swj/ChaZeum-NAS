package library

import (
	"fmt"
	"strings"
)

type DiskReading struct {
	Volume            string
	Free, Total       uint64
	State             int
	Temperature, Wear *int
	Errors            *uint64
	Problem           string
}

func DescribeDisks(disks []DiskReading) (string, string) {
	var lines, warnings []string
	for _, d := range disks {
		var details, flags []string
		if d.Problem != "" || d.Total == 0 {
			flags = append(flags, "용량 확인 실패")
		} else {
			percent := float64(d.Free) / float64(d.Total) * 100
			details = append(details, fmt.Sprintf("%.1f GB 여유 (%.0f%%)", float64(d.Free)/1e9, percent))
			if percent <= 10 {
				flags = append(flags, "공간 부족")
			}
		}
		if d.State == 1 || d.State == 2 {
			flags = append(flags, "Windows 디스크 상태 경고")
		}
		if d.Temperature != nil {
			details = append(details, fmt.Sprintf("%d°C", *d.Temperature))
			if *d.Temperature >= 60 {
				flags = append(flags, "고온")
			}
		}
		if d.Wear != nil {
			details = append(details, fmt.Sprintf("마모 %d%%", *d.Wear))
			if *d.Wear >= 90 {
				flags = append(flags, "마모 경고")
			}
		}
		if d.Errors != nil {
			details = append(details, fmt.Sprintf("복구 불가 오류 %d", *d.Errors))
			if *d.Errors > 0 {
				flags = append(flags, "디스크 오류")
			}
		}
		if d.Temperature == nil && d.Wear == nil && d.Errors == nil {
			details = append(details, "장치 센서 미제공")
		}
		if len(flags) > 0 {
			warnings = append(warnings, d.Volume+" "+strings.Join(flags, ", "))
			details = append(details, strings.Join(flags, ", "))
		}
		lines = append(lines, d.Volume+"   "+strings.Join(details, " · "))
	}
	return strings.Join(lines, "\r\n"), strings.Join(warnings, " / ")
}
