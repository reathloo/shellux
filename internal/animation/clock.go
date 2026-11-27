package animation

import "time"

// Clock supplies the refresh cadence; the clock face is drawn by render.Clock.
type Clock struct{}

func (Clock) Frame(int) string        { return "" }
func (Clock) FrameCount() int         { return 1 }
func (Clock) Interval() time.Duration { return time.Second }
