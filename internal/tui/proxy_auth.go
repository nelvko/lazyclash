package tui

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const proxyAuthAdd = "ports.auth.add"
const proxyAuthBypass = "ports.auth.bypassSection"
const proxyAuthPrefixes = "ports.skipAuthPrefixes"

type proxyAuthDraft struct {
	current app.ProxyAuthSettings
	rows    []proxyAuthRow
}

type proxyAuthRow struct {
	original, savedPassword string
	username, password      textinput.Model
}

func (r *proxyAuthRow) empty() bool {
	return r.original == "" && r.username.Value() == "" && r.password.Value() == ""
}

func (r *proxyAuthRow) credentials() app.ProxyAuthUser {
	return app.ProxyAuthUser{Username: r.username.Value(), Password: r.password.Value()}
}

func (draft *proxyAuthDraft) hasValidAccount() bool {
	counts := make(map[string]int, len(draft.rows))
	for i := range draft.rows {
		counts[draft.rows[i].username.Value()]++
	}
	for i := range draft.rows {
		user := draft.rows[i].credentials()
		if counts[user.Username] == 1 && user.Validate() == nil {
			return true
		}
	}
	return false
}

func authRowID(control string, index int) string {
	return "ports.auth." + control + "." + strconv.Itoa(index)
}

func (draft *proxyAuthDraft) target(id string) (string, int) {
	tail, ok := strings.CutPrefix(id, "ports.auth.")
	if !ok {
		return "", -1
	}
	control, index, _ := strings.Cut(tail, ".")
	i, err := strconv.Atoi(index)
	if err != nil || i < 0 || i >= len(draft.rows) {
		return "", -1
	}
	return control, i
}

func (draft *proxyAuthDraft) field(id string) *textinput.Model {
	control, i := draft.target(id)
	switch control {
	case "username":
		return &draft.rows[i].username
	case "password":
		return &draft.rows[i].password
	}
	return nil
}

func (draft *proxyAuthDraft) firstField() string {
	if len(draft.rows) > 0 {
		return authRowID("username", 0)
	}
	return proxyAuthAdd
}

func (m *Model) appendProxyAuthRow(original, password string) {
	row := proxyAuthRow{original: original, savedPassword: password, username: textinput.New(), password: textinput.New()}
	row.username.SetValue(layout.Clean(original))
	row.password.SetValue(password)
	draft := &m.ports.access.auth
	draft.rows = append(draft.rows, row)
}

func (m *Model) initProxyAuthDraft(saved app.ProxyAuthSettings, passwords map[string]string) {
	draft := &m.ports.access.auth
	*draft = proxyAuthDraft{current: saved}
	m.ports.access.sections = make(map[string]bool)
	m.ports.access.areas = map[string]*textarea.Model{proxyAuthPrefixes: newAccessTextarea(saved.SkipAuthPrefixes, "192.168.1.0/24", 3)}
	for _, name := range saved.Usernames {
		m.appendProxyAuthRow(name, passwords[name])
	}
	if len(saved.Usernames) == 0 {
		m.appendProxyAuthRow("", "")
	}
	m.ports.focus = draft.firstField()
}

func (m *Model) activateProxyAuth(id string) bool {
	p := &m.ports
	draft := &p.access.auth
	if id == proxyAuthBypass {
		p.access.sections[id] = !p.access.sections[id]
		p.focus, p.reveal = id, true
		return true
	}
	if id == proxyAuthAdd {
		m.appendProxyAuthRow("", "")
		p.focus = authRowID("username", len(draft.rows)-1)
	} else if control, i := draft.target(id); control == "remove" {
		draft.rows = slices.Delete(draft.rows, i, i+1)
		p.focus = proxyAuthAdd
		if i < len(draft.rows) {
			p.focus = authRowID("username", i)
		}
	} else {
		return false
	}
	p.reveal, p.err, p.plan = true, "", app.RuntimeSettingsPlan{}
	return true
}

func (m *Model) proxyAuthEdit(d *wizardDocument) {
	p := &m.ports
	d.line(theme.Render(m.tr("access.authHint"), theme.Muted, modalBackground, false))
	d.space()
	if len(p.access.auth.rows) == 0 {
		d.line(m.tr("access.authEmpty"))
		d.space()
	}
	for i := range p.access.auth.rows {
		m.proxyAuthAccount(d, i)
		row := &p.access.auth.rows[i]
		if row.original != "" && (row.username.Value() != row.original || row.password.Value() != row.savedPassword) {
			d.line(theme.Render(m.tr("ports.updateCredentials"), theme.Muted, modalBackground, false))
		} else {
			d.space()
		}
	}
	d.control(proxyAuthAdd, "+ "+m.tr("access.authAdd"), p.focus)
	d.space()
	prefixes, err := m.proxyAuthPrefixes()
	reviewable := err == nil && m.proxyAuthChanged(prefixes)
	d.disabled = func(id string) bool { return id == "ports.save" && !reviewable }
	summary := m.tr("access.authNoBypass")
	if err != nil {
		summary = m.tr("access.authInvalidPrefixes")
	} else if prefixes != "" {
		count := strings.Count(prefixes, "\n") + 1
		summary = m.tr("access.authOnePrefix")
		if count > 1 {
			summary = m.tr("access.authPrefixCount", count)
		}
	}
	if m.accessSection(d, m.tr("access.authBypass")+" · "+summary, proxyAuthBypass) {
		d.line(theme.Render("skip-auth-prefixes", theme.Muted, modalBackground, false))
		if p.textarea(proxyAuthPrefixes) == nil {
			d.line(theme.Render(m.tr("access.authBypassReadOnly"), theme.Muted, modalBackground, false))
			if prefixes != "" {
				d.line(theme.Render(prefixes, theme.Muted, modalBackground, false))
			}
			return
		}
		d.line(m.tr("access.authBypassHint"))
		m.accessTextarea(d, proxyAuthPrefixes, err != nil)
		if err != nil {
			d.line(theme.Render(m.localizeError(err), theme.Error, modalBackground, false))
		}
	}
}

func (m *Model) proxyAuthPrefixes() (string, error) {
	if area := m.ports.textarea(proxyAuthPrefixes); area != nil {
		return mihomo.NormalizePrefixes(area.Value())
	}
	return m.ports.access.auth.current.SkipAuthPrefixes, nil
}

func (m *Model) proxyAuthChanged(prefixes string) bool {
	draft := &m.ports.access.auth
	if prefixes != draft.current.SkipAuthPrefixes {
		return true
	}
	count := 0
	for _, row := range draft.rows {
		if row.empty() {
			continue
		}
		if row.original == "" || row.username.Value() != row.original || row.password.Value() != row.savedPassword {
			return true
		}
		count++
	}
	return count != len(draft.current.Usernames)
}

func (m *Model) proxyAuthAccount(d *wizardDocument, i int) {
	const gap = 2
	copyButton := m.accessCopyButton(authRowID("copy", i))
	removeButton := m.accessTextAction(authRowID("remove", i), m.tr("access.authRemove"), theme.ButtonDangerForeground, !m.busy)
	actions := components.Join(1, copyButton, removeButton)
	actionWidth := ansi.StringWidth(actions.Lines[0])
	fieldsWidth := d.width - actionWidth - 2*gap
	nameWidth, passwordWidth := d.width, d.width
	columns := fieldsWidth >= 36
	if columns {
		nameWidth = max(14, fieldsWidth/3)
		passwordWidth = fieldsWidth - nameWidth
	}
	name := m.accessFieldBlock(authRowID("username", i), m.tr("access.authUsername"), nameWidth)
	password := m.accessFieldBlock(authRowID("password", i), m.tr("access.authPassword"), passwordWidth)
	if columns {
		var aligned layout.Block
		aligned.Blank()
		aligned.Blank()
		aligned.Append(actions)
		appendAccessFields(d, gap, name, password, aligned)
	} else {
		appendAccessFields(d, 0, name)
		appendAccessFields(d, 0, password)
		if actionWidth <= d.width {
			appendAccessFields(d, 0, actions)
		} else {
			appendAccessFields(d, 0, copyButton)
			appendAccessFields(d, 0, removeButton)
		}
	}
}

func (m *Model) proxyAuthUsers() ([]app.ProxyAuthUser, bool) {
	p := &m.ports
	var users []app.ProxyAuthUser
	seen := make(map[string]bool)
	for i := range p.access.auth.rows {
		row := &p.access.auth.rows[i]
		row.username.Err, row.password.Err = nil, nil
		if row.empty() {
			continue
		}
		user := row.credentials()
		err := user.Validate()
		field, message := "username", ""
		switch {
		case strings.TrimSpace(user.Username) == "":
			message = m.tr("access.authUsernameRequired")
		case user.Password == "":
			field, message = "password", m.tr("access.authPasswordRequired")
		case err != nil:
			message = m.localizeError(err)
			if de, ok := errors.AsType[*diagnostic.Error](err); ok && de.Code == "diagnostic.settings.proxyAuthPassword" {
				field = "password"
			}
		case seen[user.Username]:
			message = m.tr("access.authDuplicate")
		}
		if message != "" {
			p.focus, p.err, p.reveal = authRowID(field, i), message, true
			p.field(p.focus).Err = errors.New(p.err)
			return nil, false
		}
		seen[user.Username] = true
		user.OriginalUsername = row.original
		if user.Password == row.savedPassword {
			user.Password = "" // Keep the original credential in the reviewed plan.
		}
		users = append(users, user)
	}
	return users, true
}

func (m *Model) proxyAuthReview(d *wizardDocument) {
	draft := &m.ports.access.auth
	retained := make(map[string]bool)
	for _, row := range draft.rows {
		if row.empty() {
			continue
		}
		name := layout.Clean(row.username.Value())
		retained[row.original] = true
		if row.original == "" {
			d.accessReviewRow(m.tr("access.authAdded"), name)
			continue
		}
		if name != row.original {
			d.accessReviewRow(m.tr("access.authRenamed"), layout.Clean(row.original)+" → "+name)
		}
		if row.password.Value() != row.savedPassword {
			d.accessReviewRow(m.tr("access.authPasswordChanged"), name)
		}
	}
	for _, name := range draft.current.Usernames {
		if !retained[name] {
			d.accessReviewRow(m.tr("access.authRemoved"), layout.Clean(name))
		}
	}
	current := strings.Fields(draft.current.SkipAuthPrefixes)
	next, _ := m.proxyAuthPrefixes()
	proposed := strings.Fields(next)
	for _, change := range []struct {
		label       string
		from, other []string
	}{
		{"access.authPrefixAdded", proposed, current}, {"access.authPrefixRemoved", current, proposed},
	} {
		var diff []string
		for _, prefix := range change.from {
			if _, present := slices.BinarySearch(change.other, prefix); !present {
				diff = append(diff, prefix)
			}
		}
		if len(diff) != 0 {
			d.accessReviewRow(m.tr(change.label), strings.Join(diff, ", "))
		}
	}
	d.space()
	d.line(theme.Render(m.tr("access.authManagedHint"), theme.Muted, modalBackground, false))
}
