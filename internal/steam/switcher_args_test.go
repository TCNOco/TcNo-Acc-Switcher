package steam

import (
	"reflect"
	"testing"

	"TcNo-Acc-Switcher/internal/platform"
)

func TestBuildSteamArgsCarriesConfiguredOfflineFlagThroughSwitchLaunch(t *testing.T) {
	settings := Settings{
		PlatformSettings: platform.PlatformSettings{
			LaunchArguments: "-silent -offline",
		},
	}

	got := buildSteamArgs(settings, []string{"-applaunch", "730"})
	want := []string{"-silent", "-offline", "-applaunch", "730"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildSteamArgs() = %v, want %v", got, want)
	}
	if !steamOfflineModeEnabled(settings) {
		t.Fatal("configured -offline argument should enable offline account state")
	}
	settings.LaunchArguments = "-silent"
	if steamOfflineModeEnabled(settings) {
		t.Fatal("settings without -offline should disable offline account state")
	}
}

func TestAlreadyOnSteamAccount(t *testing.T) {
	const active, other = "76561198000000100", "76561198000000200"
	users := []LoginUser{
		{SteamID64: active, AutoLogin: "1"},
		{SteamID64: other, AutoLogin: "0"},
	}
	for _, tc := range []struct {
		name    string
		target  string
		running bool
		args    []string
		want    bool
	}{
		{name: "active account, Steam running", target: active, running: true, want: true},
		// loginusers.vdf still names the account after Steam is closed.
		{name: "active account, Steam closed", target: active, want: false},
		{name: "active account with launch arguments", target: active, running: true, args: []string{"-silent"}, want: false},
		{name: "another account", target: other, running: true, want: false},
		{name: "add new", target: "", running: true, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := alreadyOnSteamAccount(users, tc.target, tc.running, tc.args); got != tc.want {
				t.Fatalf("alreadyOnSteamAccount() = %v, want %v", got, tc.want)
			}
		})
	}
}
