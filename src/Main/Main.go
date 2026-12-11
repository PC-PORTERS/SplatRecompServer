package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"splatrecompserver/src/Auth"
	"splatrecompserver/src/Config"
	"splatrecompserver/src/Match"
	"splatrecompserver/src/Nat"
	"splatrecompserver/src/Nex"
	"splatrecompserver/src/Router"
	"splatrecompserver/src/Social"
	"splatrecompserver/src/Store"
	"splatrecompserver/src/Utils"
)

func main() {
	os.Exit(Run())
}

func Run() int {
	Settings, LoadErr := Config.Load()
	if LoadErr != nil {
		fmt.Fprintln(os.Stderr, LoadErr)
		return 2
	}
	Utils.Setup(Settings.Debug)
	if Err := Serve(Settings); Err != nil {
		Utils.Errorf("%v", Err)
		fmt.Fprintln(os.Stderr, Err)
		return 1
	}
	return 0
}

func Serve(Settings Config.Config) error {
	Backend, Err := Store.Open(Settings.DatabaseUrl)
	if Err != nil {
		return Err
	}
	defer Backend.Close()
	N, _ := Backend.Count()
	Utils.Infof("players=%d", N)
	Keys := Auth.New(Backend)
	SocialSvc := Social.New(Social.AccountsAdapter{Keys: Keys, Backend: Backend})
	Matcher := Match.New(Match.Options{Fill: Settings.FillTimeout, Host: Settings.StationHost(), Port: Settings.UdpPort, Nat: nil})
	UdpRouter := Router.New(Router.Options{
		Send: nil,
		Allow: func(Pid uint32) bool {
			Bad, BanErr := Keys.Banned(Pid)
			return BanErr == nil && !Bad
		},
		Relay:   Matcher.CanRelay,
		Members: Matcher.RoomMembers,
		UuidOf: func(Pid uint32) (string, bool) {
			Id, Found, UuidErr := Keys.Uuid(Pid)
			if UuidErr != nil {
				return "", false
			}
			return Id, Found
		},
	})
	Shared := Nat.NewShared(Settings.StationHost(), nil)
	Game, Err := Nex.Start(Nex.Options{Cfg: Settings, Keys: Keys, Matcher: Matcher,
		Router: UdpRouter, Nat: Shared, Friends: SocialSvc, Idle: 180 * time.Second})
	if Err != nil {
		return Err
	}
	defer Game.Close()
	UdpRouter.Opts.Send = Game.Send
	Shared.Send = Game.Send
	Matcher.Opts.Nat = Shared
	Utils.Infof("%s", Settings.Describe())
	Wait, Cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer Cancel()
	<-Wait.Done()
	Utils.Infof("stopped")
	return nil
}
