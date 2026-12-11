package NexStream

import (
	"time"
)

func DateTime(Moment time.Time) uint64 {
	Moment = Moment.UTC()
	return uint64(Moment.Second()) |
		uint64(Moment.Minute())<<6 |
		uint64(Moment.Hour())<<12 |
		uint64(Moment.Day())<<17 |
		uint64(Moment.Month())<<22 |
		uint64(Moment.Year())<<26
}

func Time(Stamp uint64) time.Time {
	return time.Date(
		int(Stamp>>26),
		time.Month(Stamp>>22&15),
		int(Stamp>>17&31),
		int(Stamp>>12&31),
		int(Stamp>>6&63),
		int(Stamp&63),
		0,
		time.UTC,
	)
}
