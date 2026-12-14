package provider

// agy's sign-in kept apart from the Antigravity app's
// (Provider.AppApart, `magpie accounts apart agy-cli on`; off unless the
// user turns it on).
//
// agy and the Antigravity app keep one sign-in between them, the
// keyring's gemini/antigravity entry (agy_keyring.go), and the running app
// writes its account back into it each time it renews the token, about
// five minutes before it runs out. So with the app left open a switch of
// agy's account waits for it to quit, or takes the app along. A user who
// keeps the app on an account of their own, and only agy on magpie's,
// wants neither.
//
// agy has another place for its sign-in: started with
// AGY_CLI_FORCE_FILE_TOKEN_STORAGE set, agy (1.5.29) reads
// .gemini/antigravity-cli/antigravity-oauth-token under its home and not
// the keyring, on Windows too. With this on, that file is agy's sign-in
// for magpie:
//
//   - the account agy is on is read from it (AgyOn), and a switch writes it
//     alone: neither reads nor writes the keyring. The agy-cli plugin
//     still reads it, and never writes it, to tell whose it is when it
//     serves or reads the usage of the account with no home; held by
//     another account, the app's, it uses the copy it kept;
//   - the app is nothing to a switch: neither the app running nor a turn of
//     its own holds one back, it is never quit, and no Restart is offered
//     for a switch. agy still holds one back, as one running writes its
//     account back into the file;
//   - the picked account's sign-in is copied into the file, not traded with
//     what is there: every account of magpie's stays in its own home, and
//     plugin-auth.json stays as it is. Traded, the account agy had would be
//     listed among magpie's, which at the first switch may be the app's
//     own, and the one agy is on would have no home, which the agy-cli
//     plugin then reads from the keyring: the app's account again.
//
// magpie can't give the variable to an agy somebody else starts; the CLI
// says to set it where agy is started. It isn't to be set for the whole
// user: the app's language server knows the same variable.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// AgyFileStorageEnv has agy keep its sign-in in its file and not in the
// keyring.
const AgyFileStorageEnv = "AGY_CLI_FORCE_FILE_TOKEN_STORAGE"

// agyApartIs is agy-cli's AppApart and SwitchOnly, from the last good
// parse of providers.json (storedFile): one being written, or that can't
// be read, doesn't send a switch to the keyring.
func agyApartIs() (set, switches bool) {
	for _, p := range storedFile().Providers {
		if p.ID == agyCLIID {
			return p.AppApart, p.SwitchOnly
		}
	}
	return false, false
}

// AgyApartSet says agy's sign-in is set to be kept apart from the
// Antigravity app's, whether or not magpie switches agy (AgyApart).
func AgyApartSet() bool { set, _ := agyApartIs(); return set }

// AgyApart says magpie switches agy's sign-in (Only switch agy's sign-in)
// and keeps it apart from the app's. With Only switch off magpie reads and
// writes neither, and nothing differs.
func AgyApart() bool { set, switches := agyApartIs(); return set && switches }

// SetAgyApart keeps agy's sign-in apart from the Antigravity app's, or
// has the two share the keyring's again. It moves no sign-in. It can be
// turned on before Only switch is, so that magpie's first switch already
// leaves the app alone.
func SetAgyApart(on bool) error {
	p, err := Find(agyCLIID)
	if err != nil {
		return err
	}
	if !p.IsPlugin() {
		return fmt.Errorf("magpie switches no sign-in of %s's", p.Name)
	}
	if p.AppApart == on {
		return nil
	}
	p.AppApart = on
	defer forgetAgyOn() // agy's sign-in is in another place now
	return Save(*p)
}

// agyStoreHere is where the agy magpie switches keeps its sign-in: its own
// file once kept apart from the app, else the keyring.
func agyStoreHere() (agyKeyring, error) {
	if !AgyApart() {
		return agyKeyringHere()
	}
	if err := agyEnvSignedIn(); err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return agyFileStore{path: agyTokenFile(home)}, nil
}

// agyFileBackupPath keeps the sign-in agy's file held that is none of
// magpie's accounts', when a switch writes over it: it may be the only
// copy.
func agyFileBackupPath() string { return filepath.Join(settings.Dir(), "agy-file-backup.json") }

// switchAgyApart signs agy in to user, one of agy-cli's accounts, in agy's
// own file alone (AgyApart). It refuses as switchAgyLogin does, step by
// step, for agy; the Antigravity app and the keyring take no part.
func switchAgyApart(pp plugin.Provider, user string) error {
	agent := pluginAgent(pp)
	ls := pluginSide(pp)
	key := ""
	for _, l := range ls {
		if strings.EqualFold(l.User, user) {
			key = l.saved.Home
			break
		}
	}
	auths, err := plugin.AuthEntries()
	if err != nil {
		return err
	}
	raw, ok := auths[key]
	if !ok {
		return fmt.Errorf("no %s account %q", pp.Name, user)
	}
	email, homeID := agyAuthOf(raw)
	if email == "" {
		email = user
	}
	if homeID == "" {
		// agy's own while it was on the keyring: the plugin's copy of it
		homeID = agyKeptID(email)
	}
	home := agyAccountHome(homeID)
	if home == "" {
		return fmt.Errorf("%s's sign-in names no home magpie knows", user)
	}
	st, err := agyStoreHere()
	if err != nil {
		return err
	}
	live, err := st.Read()
	switch {
	case errors.Is(err, errAgyNoEntry):
		live = ""
	case err != nil:
		return fmt.Errorf("magpie couldn't read agy's sign-in in %s, so it doesn't know who agy is signed in to; nothing was changed (%v)", st.Where(), err)
	}
	var old agyStored
	if live != "" {
		if old, err = agyParse(live); err != nil {
			return fmt.Errorf("agy's sign-in in %s isn't one magpie can read; nothing was changed", st.Where())
		}
	}
	if strings.EqualFold(old.Email, email) { // on it already: only the list's order moves
		if err := switchSideLogin(agent, user, ls); err != nil {
			return err
		}
		agyPickDone() // a pick held for later is replaced by this one
		return nil
	}
	if f := agyTurnUnderWay(); f != "" && !agyTurnRefused() {
		return &AgyTurnError{File: f}
	}
	// an agy running keeps its account and writes it back over the switch
	lc, lcancel := context.WithTimeout(context.Background(), 20*time.Second)
	err = agyQuitFirst(lc)
	lcancel()
	if err != nil {
		return err
	}
	file := agyFileStore{path: agyTokenFile(home)}
	cur, err := file.Read()
	if err != nil {
		return fmt.Errorf("%s has no sign-in magpie can read in a home of its own; sign in to it again; nothing was changed", user)
	}
	if s, err := agyParse(cur); err != nil || s.Email != "" && !strings.EqualFold(s.Email, email) {
		return fmt.Errorf("%s's home holds another account's sign-in; nothing was changed", user)
	}
	ctx, cancel := context.WithTimeout(ViaLogin(context.Background(), agyCLIID, user), 30*time.Second)
	defer cancel()
	fresh, err := agyRenew(ctx, cur)
	if err != nil {
		return fmt.Errorf("%s: %w", user, err)
	}
	want, _ := agyParse(fresh)
	if fresh != cur {
		if err := file.Write(fresh); err != nil {
			return err
		}
	}
	// what agy had, unless it is an account of magpie's, whose home has it:
	// a switch between two of those leaves the copy kept before alone
	if live != "" && !agyAmong(ls, old.Email) {
		if err := writePrivateQuiet(agyFileBackupPath(), []byte(live)); err != nil {
			return fmt.Errorf("magpie couldn't keep a copy of agy's sign-in first; nothing was changed (%v)", err)
		}
	}
	putBack := func() {
		var err error
		if live == "" {
			err = os.Remove(st.Where())
		} else {
			err = st.Write(live)
		}
		if err != nil {
			log.Printf("agy: putting back the sign-in agy had in %s: %v", st.Where(), err)
		}
	}
	at := time.Now().UTC()
	if err := st.Write(fresh); err != nil { // replaced whole, or as it was
		return fmt.Errorf("%s didn't take %s's sign-in: %w", st.Where(), user, err)
	}
	back, err := st.Read()
	got, perr := agyParse(back)
	if err != nil || perr != nil || got.refreshToken() != want.refreshToken() {
		putBack()
		return fmt.Errorf("%s didn't keep %s's sign-in; agy is left on the account it had", st.Where(), user)
	}
	if err := switchSideLogin(agent, user, ls); err != nil {
		putBack()
		return err
	}
	_ = writePrivateQuiet(agySwitchedPath(), []byte(time.Now().UTC().Format(time.RFC3339Nano)))
	if err := noteAgySwitch(AgySwitch{At: at, From: old.Email, To: email}); err != nil {
		log.Printf("agy: noting the switch for Usage: %v", err)
	}
	log.Printf("agy: signed in to %s (was %s) in %s; the Antigravity app keeps its own account", email, firstNonEmpty(old.Email, "no one"), st.Where())
	agyPickDone()
	return nil
}

// agyAmong says email is one of agy-cli's accounts ls.
func agyAmong(ls []sideLogin, email string) bool {
	for _, l := range ls {
		if strings.EqualFold(strings.TrimSpace(l.User), email) {
			return true
		}
	}
	return false
}

// agyFirstWithRoom is nextAgyLogin for an agy kept apart from the app and
// on none of agy-cli's accounts: on is the account in its file, "" for no
// sign-in. It is then for magpie's accounts alone, and is signed in to the
// first of spares with room.
func agyFirstWithRoom(ctx context.Context, on string, spares []string) (from, to string, ok bool, why string) {
	share, _ := loginSwitching(agyCLIID)
	now := time.Now()
	u := someLoginUsage(agySwitchReading(ctx), agyCLIID, spares...)
	for _, user := range spares {
		if q, known := u[user]; known && agyHasRoom(q, nil, share, AccountCapsOf(agyCLIID, user), now) {
			return on, user, true, ""
		}
	}
	return "", "", false, fmt.Sprintf("agy is signed in to %s, none of agy-cli's accounts in magpie, and none of those is known to have room", firstNonEmpty(on, "no account"))
}

// agySwitchWhy is why magpie switches agy off from by itself, for the log.
func agySwitchWhy(from string) string {
	if AgyApart() {
		for _, l := range Logins(agyCLIID) {
			if strings.EqualFold(l.User, from) {
				return from + " has used its allowance"
			}
		}
		return "agy is on none of agy-cli's accounts in magpie" // agyFirstWithRoom
	}
	return from + " has used its allowance"
}
