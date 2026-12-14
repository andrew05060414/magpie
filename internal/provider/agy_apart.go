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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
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

// agyFileBackupPath keeps live, the sign-in agy's file held that no
// account of magpie's has a copy of, when a switch writes over it: it may
// be the only one (agyKeepReplaced). Each sign-in, told by its refresh
// token, has a file of its own, so that one kept never writes over
// another's; the name gives away neither the account nor the token.
func agyFileBackupPath(live string) string {
	id := live
	if s, err := agyParse(live); err == nil && s.refreshToken() != "" {
		id = s.refreshToken()
	}
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(settings.Dir(), "agy-file-backup-"+hex.EncodeToString(sum[:8])+".json")
}

// switchAgyApart signs agy in to user, one of agy-cli's accounts, in agy's
// own file alone (AgyApart). It refuses as switchAgyLogin does, step by
// step, for agy; the Antigravity app and the keyring take no part.
func switchAgyApart(pp plugin.Provider, user string) error {
	agent := pluginAgent(pp)
	ls := pluginSide(pp)
	auths, err := plugin.AuthEntries()
	if err != nil {
		return err
	}
	email, file, err := agyCopyOf(ls, auths, user)
	if err != nil {
		return err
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
	cur, err := agyCopyRead(file, email, user)
	if err != nil {
		return err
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
	if live != "" {
		if err := agyKeepReplaced(ls, auths, old, live); err != nil {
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

// agyCopyOf is the email of user, one of agy-cli's accounts ls, and the
// file its own copy of its sign-in is in, there or not: its home's, or,
// for agy's own while agy was on the keyring, the one the plugin keeps
// (agyKeptID).
func agyCopyOf(ls []sideLogin, auths map[string]json.RawMessage, user string) (email string, file agyFileStore, err error) {
	for _, l := range ls {
		raw, ok := auths[l.saved.Home]
		if !ok || !strings.EqualFold(l.User, user) {
			continue
		}
		email, id := agyAuthOf(raw)
		if email == "" {
			email = user
		}
		if id == "" {
			id = agyKeptID(email)
		}
		home := agyAccountHome(id)
		if home == "" {
			return "", file, fmt.Errorf("%s's sign-in names no home magpie knows", user)
		}
		return email, agyFileStore{path: agyTokenFile(home)}, nil
	}
	return "", file, fmt.Errorf("no Antigravity CLI account %q", user)
}

// agyCopyRead is the sign-in in file, user's own copy, refused when there
// is none or it is another account's.
func agyCopyRead(file agyFileStore, email, user string) (string, error) {
	cur, err := file.Read()
	if err != nil {
		return "", fmt.Errorf("%s has no sign-in magpie can read in a home of its own; sign in to it again; nothing was changed", user)
	}
	if s, err := agyParse(cur); err != nil || s.Email != "" && !strings.EqualFold(s.Email, email) {
		return "", fmt.Errorf("%s's home holds another account's sign-in; nothing was changed", user)
	}
	return cur, nil
}

// agyKeepReplaced keeps live, the sign-in old that a switch is about to
// write over. Being listed is no copy: an account a switch put in this
// file before agy was kept apart (Linux with no keyring, where the two
// share it) was left with no home. One of agy-cli's whose own copy is the
// same sign-in needs nothing; one with no copy is given it, where a
// switch back reads it (agyCopyOf); any other goes to agyFileBackupPath.
func agyKeepReplaced(ls []sideLogin, auths map[string]json.RawMessage, old agyStored, live string) error {
	if _, file, err := agyCopyOf(ls, auths, old.Email); err == nil {
		cur, err := file.Read()
		if errors.Is(err, errAgyNoEntry) {
			return file.Write(live)
		}
		if s, perr := agyParse(cur); err == nil && perr == nil && strings.EqualFold(s.Email, old.Email) && s.refreshToken() == old.refreshToken() {
			return nil
		}
	}
	return writePrivateQuiet(agyFileBackupPath(live), []byte(live))
}

// agyWithCopies is those of users, agy-cli's accounts, a switch can sign
// agy in to while it is kept apart: each with a copy of its own to give.
// One with none is passed over, so that it doesn't keep magpie from the
// next.
func agyWithCopies(users []string) []string {
	pp, ok := PluginOf(agyCLIID)
	auths, err := plugin.AuthEntries()
	if !ok || err != nil {
		return nil
	}
	ls := pluginSide(pp)
	return slices.DeleteFunc(slices.Clone(users), func(user string) bool {
		email, file, err := agyCopyOf(ls, auths, user)
		if err == nil {
			_, err = agyCopyRead(file, email, user)
		}
		return err != nil
	})
}

// agyAnyRoom says q shows room for an agy whose model isn't known: read,
// not spent outright, and a pool below share, or, with no pools told
// apart, a window of the whole account's.
func agyAnyRoom(q SubscriptionQuota, share float64, caps WindowCaps, now time.Time) bool {
	past, all := agyPoolsPast(q, share, caps, now)
	if q.Error != "" || all {
		return false
	}
	pools, whole := false, false
	for _, w := range q.Windows {
		switch {
		case w.Model != "" || w.Family != "" || w.Text:
		case w.Pool == "":
			whole = true
		case !slices.Contains(past, w.Pool):
			return true
		default:
			pools = true
		}
	}
	return whole && !pools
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
		if q, known := u[user]; known && agyAnyRoom(q, share, AccountCapsOf(agyCLIID, user), now) {
			return on, user, true, ""
		}
	}
	return "", "", false, fmt.Sprintf("agy is signed in to %s, none of agy-cli's accounts in magpie, and none of those with a sign-in of its own to copy is known to have room", firstNonEmpty(on, "no account"))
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
