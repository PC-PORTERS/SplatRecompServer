package Utils

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

var (
	Lock    sync.Mutex
	Target  io.Writer = os.Stderr
	Verbose bool
)

func Setup(Debug bool) {
	Lock.Lock()
	defer Lock.Unlock()
	Verbose = Debug
	Target = os.Stderr
}

func SetTarget(Next io.Writer) {
	Lock.Lock()
	defer Lock.Unlock()
	Target = Next
}

func Write(Level string, Text string) {
	Line := fmt.Sprintf("%s splatrecomp %s %s\n", time.Now().Format("2006-01-02 15:04:05,000"), Level, Text)
	Lock.Lock()
	defer Lock.Unlock()
	_, _ = io.WriteString(Target, Line)
}

func Format(Text string, Args ...any) string {
	return fmt.Sprintf(Text, Args...)
}

func Debugf(Text string, Args ...any) {
	if Verbose {
		Write("DEBUG", Format(Text, Args...))
	}
}

func Infof(Text string, Args ...any) {
	Write("INFO", Format(Text, Args...))
}

func Warnf(Text string, Args ...any) {
	Write("WARNING", Format(Text, Args...))
}

func Errorf(Text string, Args ...any) {
	Write("ERROR", Format(Text, Args...))
}
