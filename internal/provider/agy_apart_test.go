package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
)

// agyUntouched is the keyring entry the Antigravity app is signed in by:
// any read or write of it fails the test.
type agyUntouched struct{ t *testing.T }

func (k agyUntouched) Where() string { return "the app's keyring" }
func (k agyUntouched) Read() (string, error) {
	k.t.Error("the keyring was read")
	return "", errAgyNoEntry
}
func (k agyUntouched) Write(string) error {
	k.t.Error("the keyring was written")
	return nil
}

var agyTheApp = proc.Kin{PID: 10, PPID: 1, Args: `"C:\Users\u\AppData\Local\Programs\antigravity\Antigravity.exe"`}

// agyApartWorld is agyWorld with agy kept apart from the Antigravity app:
// the app runs in the middle of a turn, its keyring entry and its quit fail
// the test when touched, and agy's own file holds app@x.com, the account
// the app is on and none of magpie's. a@x.com, listed as agy's own, is kept
// by the plugin in its own home. file is agy's own.
func agyApartWorld(t *testing.T) (w *agyWorldT, file string) {
	t.Helper()
	w = agyWorld(t, true)
	home, _ := os.UserHomeDir()
	agyPut(t, agyTokenFile(agyAccountHome(agyKeptID("a@x.com"))), agyValue("a@x.com", "ra", "acc-a", time.Now().Add(time.Hour)))
	file = agyTokenFile(home)
	agyPut(t, file, agyValue("app@x.com", "rapp", "acc-app", time.Now().Add(time.Hour)))
	agyPut(t, agyConversation(t, home, "c1.db-wal"), "a step")
	agyRunning(t, agyTheApp)
	agyKeyringHere = func() (agyKeyring, error) { return agyUntouched{t}, nil }
	old := AgyAppQuit
	AgyAppQuit = func(context.Context) (func(context.Context) error, error) {
		t.Error("the Antigravity app was asked to quit")
		return nil, errors.New("no")
	}
	t.Cleanup(func() { AgyAppQuit = old })
	if err := SetAgyApart(true); err != nil {
		t.Fatal(err)
	}
	return w, file
}

func agyPut(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func agyGot(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Kept apart, a pick signs agy in to the account in agy's own file, with
// the Antigravity app open and in the middle of a turn: the pick is made
// at once, the app is neither waited for nor quit, the keyring neither read
// nor written, and the account the app is on isn't taken in among
// magpie's. Every account stays in its own home, so plugin-auth.json is
// as it was, byte for byte.
func TestAgyApartSwitchLeavesTheAppAlone(t *testing.T) {
	w, file := agyApartWorld(t)
	was, auth := agyGot(t, file), agyGot(t, plugin.AuthPath())
	if on, where, err := AgyOn(); err != nil || on != "app@x.com" || where != file {
		t.Fatalf("AgyOn = %q in %q, %v", on, where, err)
	}
	pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
	if err != nil || pick != nil {
		t.Fatalf("the pick: %+v, %v", pick, err)
	}
	s, err := agyParse(agyGot(t, file))
	if err != nil || s.Email != "b@x.com" || s.refreshToken() != "rb" || s.Token["access_token"] != "fresh-b" {
		t.Fatalf("agy's file holds %+v, %v", s, err)
	}
	if got := agyGot(t, agyTokenFile(w.bHome)); got != agyGot(t, file) {
		t.Fatalf("b's home holds %s", got)
	}
	if got := agyGot(t, agyFileBackupPath(was)); got != was {
		t.Fatalf("the copy of what agy had: %s", got)
	}
	if on, _, err := AgyOn(); err != nil || on != "b@x.com" || agyFirst(t) != "b@x.com" {
		t.Fatalf("after the switch agy is on %q, first %q, %v", on, agyFirst(t), err)
	}
	if time.Since(AgySwitchedAt()) > time.Minute {
		t.Fatalf("AgySwitchedAt = %v", AgySwitchedAt())
	}
	if got := agyGot(t, plugin.AuthPath()); got != auth {
		t.Fatalf("plugin-auth.json changed by the first switch:\n%s\nwas\n%s", got, auth)
	}

	// to the account listed as agy's own, from the copy kept of it: Google
	// is down, its access token has an hour to run
	w.googleUp.Store(false)
	if err := SwitchLogin(agyCLIID, "a@x.com"); err != nil {
		t.Fatal(err)
	}
	if s, _ := agyParse(agyGot(t, file)); s.Email != "a@x.com" || s.refreshToken() != "ra" || agyFirst(t) != "a@x.com" {
		t.Fatalf("agy's file holds %+v, first %q", s, agyFirst(t))
	}
	if got := agyGot(t, agyFileBackupPath(was)); got != was {
		t.Fatalf("a switch between magpie's accounts wrote over the copy: %s", got)
	}
	if got := agyGot(t, plugin.AuthPath()); got != auth {
		t.Fatalf("plugin-auth.json changed:\n%s\nwas\n%s", got, auth)
	}
	sw, err := AgySwitches()
	if err != nil || len(sw) != 2 || sw[0].From != "app@x.com" || sw[0].To != "b@x.com" || sw[1].To != "a@x.com" {
		t.Fatalf("the record of switches: %+v, %v", sw, err)
	}
}

// Off, the default, and off again after it was on, the app still holds a
// switch back, and agy's file is nothing to magpie. With Only switch agy's
// sign-in off it is on record but changes nothing.
func TestAgyApartOffIsAsBefore(t *testing.T) {
	w := agyWorld(t, true)
	home, _ := os.UserHomeDir()
	file := agyTokenFile(home)
	agyPut(t, file, agyValue("app@x.com", "rapp", "acc-app", time.Now().Add(time.Hour)))
	was := agyGot(t, file)
	agyRunning(t, agyTheApp)
	check := func(when string) {
		t.Helper()
		if AgyApart() {
			t.Fatalf("%s: AgyApart", when)
		}
		var run *AgyRunning
		if err := SwitchLogin(agyCLIID, "b@x.com"); !errors.As(err, &run) || !run.App {
			t.Fatalf("%s: a switch with the app open = %v", when, err)
		}
		if on, where, err := AgyOn(); on != "a@x.com" || where != w.kr.Where() || err != nil {
			t.Fatalf("%s: AgyOn = %q in %q, %v", when, on, where, err)
		}
		if agyGot(t, file) != was || len(w.kr.writes) != 0 {
			t.Fatalf("%s: something was written", when)
		}
	}
	check("by default")
	for _, on := range []bool{true, false} {
		if err := SetAgyApart(on); err != nil || AgyApartSet() != on || AgyApart() != on {
			t.Fatalf("SetAgyApart(%v) = %v; set %v, on %v", on, err, AgyApartSet(), AgyApart())
		}
	}
	check("turned off again")

	if err := SetAgyApart(true); err != nil {
		t.Fatal(err)
	}
	if err := SetSwitchOnly(agyCLIID, false); err != nil {
		t.Fatal(err)
	}
	if !AgyApartSet() || AgyApart() {
		t.Fatalf("with Only switch off: set %v, on %v", AgyApartSet(), AgyApart())
	}
}

// Turned on before Only switch is, as the CLI tells a user to: from the
// moment Only switch is on, agy is on what its file says, whatever was
// read of the keyring before, and the keyring isn't read again.
func TestAgyApartOnBeforeSwitchOnly(t *testing.T) {
	agyWorld(t, true)
	home, _ := os.UserHomeDir()
	agyPut(t, agyTokenFile(home), agyValue("app@x.com", "rapp", "acc-app", time.Now().Add(time.Hour)))
	agyRunning(t, agyTheApp)
	if on, _, err := AgyOnHeld(); on != "a@x.com" || err != nil {
		t.Fatalf("before: AgyOnHeld = %q, %v", on, err)
	}
	if err := SetSwitchOnly(agyCLIID, false); err != nil {
		t.Fatal(err)
	}
	if err := SetAgyApart(true); err != nil {
		t.Fatal(err)
	}
	agyKeyringHere = func() (agyKeyring, error) { return agyUntouched{t}, nil }
	if err := SetSwitchOnly(agyCLIID, true); err != nil {
		t.Fatal(err)
	}
	if on, _, err := AgyOnHeld(); on != "app@x.com" || err != nil {
		t.Fatalf("AgyOnHeld = %q, %v", on, err)
	}
	if err := SwitchLogin(agyCLIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if on, _, err := AgyOnHeld(); on != "b@x.com" || err != nil {
		t.Fatalf("after a switch: AgyOnHeld = %q, %v", on, err)
	}
}

// agy itself still holds a switch back: one running writes its account
// back into the file, and a turn of its own isn't cut in two.
func TestAgyApartStillWaitsForAgy(t *testing.T) {
	_, file := agyApartWorld(t)
	was := agyGot(t, file)
	agyRunning(t, agyTheApp, proc.Kin{PID: 20, PPID: 1, Args: "/u/bin/agy chat"})
	var run *AgyRunning
	if err := SwitchLogin(agyCLIID, "b@x.com"); !errors.As(err, &run) || run.App || len(run.PIDs) != 1 {
		t.Fatalf("with agy running: %v (%+v)", err, run)
	}
	agyRunning(t, agyTheApp)
	home, _ := os.UserHomeDir()
	wal := filepath.Join(home, ".gemini", "antigravity-cli", "conversations", "c2.db-wal")
	agyPut(t, wal, "a step")
	var turn *AgyTurnError
	if err := SwitchLogin(agyCLIID, "b@x.com"); !errors.As(err, &turn) || turn.File != wal {
		t.Fatalf("in the middle of agy's turn: %v", err)
	}
	if agyGot(t, file) != was {
		t.Fatal("agy's file was written")
	}
}

// Every refusal leaves agy's file as it was, or absent as it was.
func TestAgyApartRefusals(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(t *testing.T, w *agyWorldT, file string)
		user string
		want string
	}{
		{"agy's file unreadable", func(t *testing.T, w *agyWorldT, file string) { agyPut(t, file, `{"token":`) }, "b@x.com", "isn't one magpie can read"},
		{"signed out at Google", func(t *testing.T, w *agyWorldT, _ string) { w.refuse.Store(true) }, "b@x.com", "sign in to it again"},
		{"another account's home", func(t *testing.T, w *agyWorldT, _ string) {
			agyPut(t, agyTokenFile(w.bHome), agyValue("c@x.com", "rc", "acc-c", time.Now().Add(time.Hour)))
		}, "b@x.com", "another account's sign-in"},
		{"agy's own with no copy kept", func(t *testing.T, _ *agyWorldT, _ string) {
			if err := os.Remove(agyTokenFile(agyAccountHome(agyKeptID("a@x.com")))); err != nil {
				t.Fatal(err)
			}
		}, "a@x.com", "sign in to it again"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, file := agyApartWorld(t)
			c.set(t, w, file)
			was, auth := agyGot(t, file), agyGot(t, plugin.AuthPath())
			if err := SwitchLogin(agyCLIID, c.user); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("SwitchLogin = %v, want %q", err, c.want)
			}
			if agyGot(t, file) != was || agyGot(t, plugin.AuthPath()) != auth {
				t.Fatal("something was written")
			}
			if !AgySwitchedAt().IsZero() {
				t.Fatal("the switch is on record")
			}
		})
	}
}

// Switch by itself, with the app open and in a turn throughout: agy on the
// app's account (as the first time), or with no sign-in in its file, is
// signed in to magpie's first account with room, and on a spent one to the
// next, without waiting.
func TestAgyApartSwitchesByItself(t *testing.T) {
	soon := time.Now().Add(3 * time.Hour)
	room := SubscriptionQuota{Windows: []QuotaWindow{agyPoolWindow("Gemini", 5, soon)}}
	spent := SubscriptionQuota{Windows: []QuotaWindow{agyPoolWindow("Gemini", 100, soon)}}
	held := SubscriptionQuota{Held: true}
	for _, c := range []struct {
		name string
		on   string // the account in agy's file, "" for no file
		a, b SubscriptionQuota
		to   string
		why  string
	}{
		{"on the app's account", "app@x.com", held, room, "b@x.com", ""},
		{"no sign-in", "", held, room, "b@x.com", ""},
		{"on the app's account, none with room", "app@x.com", held, SubscriptionQuota{Error: "agy didn't answer"}, "", "is known to have room"},
		{"every pool of the one with a reading spent", "app@x.com", held, spent, "", "is known to have room"},
		{"a reading with no window", "app@x.com", held, SubscriptionQuota{}, "", "is known to have room"},
		{"one pool of two spent", "app@x.com", held, SubscriptionQuota{Windows: []QuotaWindow{agyPoolWindow("Gemini", 100, soon), agyPoolWindow("Claude", 5, soon)}}, "b@x.com", ""},
		{"on one spent", "a@x.com", spent, room, "b@x.com", ""},
		{"on one with room", "a@x.com", room, room, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, file := agyApartWorld(t)
			if c.on == "" {
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
			} else {
				agyPut(t, file, agyValue(c.on, "r", "acc", time.Now().Add(time.Hour)))
			}
			if err := SetAutoSwitch(agyCLIID, true); err != nil {
				t.Fatal(err)
			}
			agyUsage(t, map[string]SubscriptionQuota{"a@x.com": c.a, "b@x.com": c.b})
			to, waiting, err := SwitchAgyWhenSpent(context.Background())
			if err != nil || waiting || to != c.to {
				t.Fatalf("SwitchAgyWhenSpent = %q, waiting %v, %v; want %q", to, waiting, err, c.to)
			}
			want := c.on
			if c.to != "" {
				want = c.to
			}
			if on, _, err := AgyOn(); err != nil || on != want {
				t.Fatalf("agy is on %q, %v; want %q", on, err, want)
			}
			agyPending.Lock()
			why := agyPending.whyNot
			agyPending.Unlock()
			if c.why == "" && why != "" || !strings.Contains(why, c.why) {
				t.Fatalf("why not: %q, want %q", why, c.why)
			}
		})
	}
}

// Switch by itself passes over an account with no copy of its own to
// give, first in the order and with room, for the next that has one.
func TestAgyApartPassesOverOneWithNoCopy(t *testing.T) {
	soon := time.Now().Add(3 * time.Hour)
	room := SubscriptionQuota{Windows: []QuotaWindow{agyPoolWindow("Gemini", 5, soon)}}
	_, file := agyApartWorld(t)
	if err := os.Remove(agyTokenFile(agyAccountHome(agyKeptID("a@x.com")))); err != nil {
		t.Fatal(err)
	}
	if err := SetAutoSwitch(agyCLIID, true); err != nil {
		t.Fatal(err)
	}
	agyUsage(t, map[string]SubscriptionQuota{"a@x.com": room, "b@x.com": room})
	if to, _, err := SwitchAgyWhenSpent(context.Background()); err != nil || to != "b@x.com" {
		t.Fatalf("SwitchAgyWhenSpent = %q, %v", to, err)
	}
	if s, _ := agyParse(agyGot(t, file)); s.Email != "b@x.com" {
		t.Fatalf("agy's file holds %q", s.Email)
	}
}

// An account listed as agy's own whose one sign-in is in agy's file, as a
// switch leaves it where agy and the app share that file, is given a copy
// before it is written over, and can be switched back to. One whose copy
// is another sign-in has the one in the file kept aside.
func TestAgyApartKeepsTheOnlyCopyOfAListedAccount(t *testing.T) {
	w, file := agyApartWorld(t)
	kept := agyTokenFile(agyAccountHome(agyKeptID("a@x.com")))
	if err := os.Remove(kept); err != nil {
		t.Fatal(err)
	}
	only := agyValue("a@x.com", "ra-only", "acc-a", time.Now().Add(time.Hour))
	agyPut(t, file, only)
	if err := SwitchLogin(agyCLIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if got := agyGot(t, kept); got != only {
		t.Fatalf("a's copy: %s", got)
	}
	w.googleUp.Store(false)
	if err := SwitchLogin(agyCLIID, "a@x.com"); err != nil {
		t.Fatalf("back to a: %v", err)
	}
	if s, _ := agyParse(agyGot(t, file)); s.refreshToken() != "ra-only" {
		t.Fatalf("agy's file holds %+v", s)
	}

	w.googleUp.Store(true)
	newer := agyValue("a@x.com", "ra-newer", "acc-a", time.Now().Add(time.Hour))
	agyPut(t, file, newer)
	if err := SwitchLogin(agyCLIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if agyGot(t, agyFileBackupPath(newer)) != newer || agyGot(t, kept) != only {
		t.Fatal("a sign-in of a's that differs from its copy wasn't kept aside")
	}

	// another account's, kept aside after it, leaves it there
	other := agyValue("app@x.com", "rapp", "acc-app", time.Now().Add(time.Hour))
	agyPut(t, file, other)
	if err := SwitchLogin(agyCLIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if agyGot(t, agyFileBackupPath(other)) != other || agyGot(t, agyFileBackupPath(newer)) != newer {
		t.Fatal("one sign-in kept aside was written over by another")
	}
}

// A pick held while agy runs was for agy alone: agy joined to the app
// again before agy quits drops it, and the app's sign-in isn't written.
func TestAgyApartHeldPickDroppedWhenJoinedAgain(t *testing.T) {
	_, file := agyApartWorld(t)
	was := agyGot(t, file)
	agyRunning(t, agyTheApp, proc.Kin{PID: 20, PPID: 1, Args: "/u/bin/agy chat"})
	if pick, err := SwitchLoginHow(agyCLIID, "b@x.com"); err != nil || pick == nil || !pick.Waiting || pick.App || pick.Quits {
		t.Fatalf("the pick: %+v, %v", pick, err)
	}
	if err := SetAgyApart(false); err != nil {
		t.Fatal(err)
	}
	agyRunning(t)
	retryAgyPick(context.Background())
	if agyPickWaiting() {
		t.Fatal("the pick is still held")
	}
	if agyGot(t, file) != was || !AgySwitchedAt().IsZero() {
		t.Fatal("the switch was made")
	}

	// kept apart throughout, it is made once agy has quit
	if err := SetAgyApart(true); err != nil {
		t.Fatal(err)
	}
	agyRunning(t, agyTheApp, proc.Kin{PID: 20, PPID: 1, Args: "/u/bin/agy chat"})
	if pick, err := SwitchLoginHow(agyCLIID, "b@x.com"); err != nil || pick == nil || !pick.Waiting {
		t.Fatalf("the second pick: %+v, %v", pick, err)
	}
	agyRunning(t, agyTheApp)
	retryAgyPick(context.Background())
	if s, _ := agyParse(agyGot(t, file)); agyPickWaiting() || s.Email != "b@x.com" {
		t.Fatalf("still held %v, agy's file holds %q", agyPickWaiting(), s.Email)
	}
}

// It is this computer's own: a list from another computer neither turns it
// off here nor on.
func TestAgyApartStaysHere(t *testing.T) {
	agyWorld(t, true)
	if err := SetAgyApart(true); err != nil {
		t.Fatal(err)
	}
	here, err := Find(agyCLIID)
	if err != nil {
		t.Fatal(err)
	}
	there := *here
	there.AppApart = false
	if err := Mirror([]Provider{there}, nil); err != nil || !AgyApartSet() {
		t.Fatalf("after another computer's list: set %v, %v", AgyApartSet(), err)
	}
	if err := Mirror(nil, nil); err != nil {
		t.Fatal(err)
	}
	there.AppApart = true
	if err := Mirror([]Provider{there}, nil); err != nil || AgyApartSet() {
		t.Fatalf("new here from another computer: set %v, %v", AgyApartSet(), err)
	}
}
