package Config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Listen      string
	UdpPort     int
	Advertise   string
	DatabaseUrl string
	MinTag      string
	LatestTag   string
	AcceptDev   bool
	AcceptAll   bool
	FillTimeout float64
	Debug       bool
}

type Error struct {
	Message string
}

func (Value *Error) Error() string {
	return Value.Message
}

func EnvBool(Key string) bool {
	Text := strings.ToLower(strings.TrimSpace(os.Getenv(Key)))
	return Text == "1" || Text == "true" || Text == "yes"
}

func Getenv(Key string, Fallback string) string {
	Value := strings.TrimSpace(os.Getenv(Key))
	if Value == "" {
		return Fallback
	}
	return Value
}

func Load() (Config, error) {
	Result := Config{
		Listen:      Getenv("LISTEN", "0.0.0.0"),
		Advertise:   strings.TrimSpace(os.Getenv("ADVERTISE")),
		DatabaseUrl: strings.TrimSpace(os.Getenv("DATABASE_URL")),
		MinTag:      strings.TrimSpace(os.Getenv("MIN_TAG")),
		LatestTag:   strings.TrimSpace(os.Getenv("LATEST_TAG")),
		FillTimeout: 90,
	}
	PortText := strings.TrimSpace(os.Getenv("UDP_PORT"))
	if PortText == "" {
		PortText = "60000"
	}
	Port, PortErr := strconv.Atoi(PortText)
	if PortErr != nil || Port < 1 || Port > 65535 {
		return Result, &Error{Message: fmt.Sprintf("UDP_PORT %q out of 1..65535", PortText)}
	}
	Result.UdpPort = Port
	if FillText := strings.TrimSpace(os.Getenv("FILL_TIMEOUT")); FillText != "" {
		Fill, FillErr := strconv.ParseFloat(FillText, 64)
		if FillErr != nil || !(Fill > 0) {
			return Result, &Error{Message: fmt.Sprintf("FILL_TIMEOUT %q not positive", FillText)}
		}
		Result.FillTimeout = Fill
	}
	Result.Debug = EnvBool("DEBUG")
	Result.AcceptDev = EnvBool("ACCEPT_DEV")
	Result.AcceptAll = EnvBool("ACCEPT_ALL")
	if Result.DatabaseUrl == "" {
		return Result, &Error{Message: "DATABASE_URL empty"}
	}
	if Result.LatestTag == "" {
		Result.LatestTag = Result.MinTag
	}
	if Result.Listen == "" {
		return Result, &Error{Message: "LISTEN empty"}
	}
	return Result, nil
}

func (Value Config) StationHost() string {
	if Value.Advertise != "" {
		return Value.Advertise
	}
	if Value.Listen == "0.0.0.0" || Value.Listen == "::" {
		return ""
	}
	return Value.Listen
}

func (Value Config) Describe() string {
	return fmt.Sprintf(
		"listen=%s advertise=%s udp=%d min_tag=%s latest_tag=%s accept_dev=%t accept_all=%t fill=%.0f debug=%t",
		Value.Listen, Value.StationHost(), Value.UdpPort, Value.MinTag, Value.LatestTag, Value.AcceptDev, Value.AcceptAll, Value.FillTimeout, Value.Debug)
}
