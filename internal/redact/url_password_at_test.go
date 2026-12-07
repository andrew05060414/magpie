package redact

import (
	"regexp"
	"testing"
)

// A password with an @ of its own, typed as it is and not as %40, ends at
// the last @ before the host, as what reads the URL takes it.
// mysql://root:P@ssw0rd@localhost went as written, since no three characters
// stood before its first @, and of app:s3cr3t@2026@db only s3cr3t was
// masked: the half after it went to the vendor.
func TestURLPasswordWithAnAtIsMaskedWhole(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	ph := `\{\{PASSWORD_[a-z2-7]{8}\}\}`
	for _, c := range []struct {
		in, want string
		o        Options
	}{
		{in: "mysql://root:P@ssw0rd@localhost:3306/shop", want: `^mysql://root:` + ph + `@localhost:3306/shop$`},
		{in: "DATABASE_URL=postgres://app:s3cr3t@2026@db.acme-corp.cn:5432/x", want: `^DATABASE_URL=postgres://app:` + ph + `@db\.acme-corp\.cn:5432/x$`},
		{in: "redis://:r3dis@Pass@cache.acme-corp.cn:6379/0", want: `^redis://:` + ph + `@cache\.acme-corp\.cn:6379/0$`},
		// an address given as an anonymous FTP's password is the password,
		// all of it, with addresses masked too
		{in: "ftp://anonymous:rkato@quill.dev@ftp.acme-corp.cn/pub", o: Options{Secrets: true, Personal: true}, want: `^ftp://anonymous:` + ph + `@ftp\.acme-corp\.cn/pub$`},
	} {
		if !c.o.Personal {
			c.o.Secrets = true
		}
		if out, n := Mask(c.in, c.o); n != 1 || !regexp.MustCompile(c.want).MatchString(out) {
			t.Errorf("%q: %d masked, went as %q", c.in, n, out)
		}
	}
}

// What comes after the host is not the password's: an @ in the path or the
// query, and the next URL of a list written with no space.
func TestURLPasswordEndsBeforeTheHost(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	o := Options{Secrets: true}
	ph := `\{\{PASSWORD_[a-z2-7]{8}\}\}`
	for _, c := range []struct{ in, want string }{
		{"postgres://app:hunter2pass@db.acme-corp.cn:5432/x?notify=ops@acme-corp.cn", `^postgres://app:` + ph + `@db\.acme-corp\.cn:5432/x\?notify=ops@acme-corp\.cn$`},
		{"https://ci:hunter2pass@git.acme-corp.cn/team/app.git@v1.2.3", `^https://ci:` + ph + `@git\.acme-corp\.cn/team/app\.git@v1\.2\.3$`},
		{"amqp://app:hunter2pass@mq1:5672,amqp://app:hunter2pass@mq2:5672", `^amqp://app:` + ph + `@mq1:5672,amqp://app:` + ph + `@mq2:5672$`},
	} {
		if out, _ := Mask(c.in, o); !regexp.MustCompile(c.want).MatchString(out) {
			t.Errorf("%q went as %q", c.in, out)
		}
	}
}
