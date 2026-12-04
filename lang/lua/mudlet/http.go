// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/fetch"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

// Mudlet's HTTP functions (TLuaInterpreterNetworking.cpp: getHTTP, postHTTP, putHTTP,
// deleteHTTP, customHTTP, downloadFile; TLuaInterpreter.cpp: slot_httpRequestFinished,
// handleHttpOK, createHttpResponseTable) as thin wrappers over the engine's HTTP capability:
// lua.Runtime.HTTP, which the client implements with a fetch.Gate (docs/design/03, "fetch").
//
// What Mudlet does, we do: argument errors raise; a url that is invalid or not http(s) answers
// nil and a message; everything else answers true and the url, and the outcome arrives later as
// Mudlet's events with Mudlet's argument lists (sys<Verb>HttpDone / sys<Verb>HttpError,
// sysDownloadDone / sysDownloadError, sysDownloadFileProgress). A network failure never raises.
//
// What we add, deliberately (doc 14): https only, plain http where the world allows it (a
// refusal is the error event, as a network failure would be); a package reaches a host only
// with net:<host>, asked once per host (a denial is the error event); the response body is
// capped (fetch's cap); downloadFile writes, and copies local files, only inside the Mudlet home
// (/profile, and /mudlet-lua read-only), with the package folder rule.

// mudletUserAgent is what MudletApp::setNetworkRequestDefaults sends, naming us as well: servers
// that answer Mudlet differently (package repositories) keep doing so.
var mudletUserAgent = "Mozilla/5.0 (Mudlet/" + MudletVersion + "; WaypointMU)"

// httpVerb is one of Mudlet's request kinds: the event names and argument order differ.
type httpVerb int

const (
	verbGet httpVerb = iota
	verbDownload
	verbPost
	verbPut
	verbDelete
	verbCustom
)

var verbEvent = map[httpVerb]string{verbGet: "sysGetHttp", verbPost: "sysPostHttp", verbPut: "sysPutHttp",
	verbDelete: "sysDeleteHttp", verbCustom: "sysCustomHttp"}

// schemeRE is a url scheme (RFC 3986), as QUrl reads it.
var schemeRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.\-]*:`)

// userURL is QUrl::fromUserInput: a local path becomes a file: url, a url with a scheme stays, a
// bare host gets http://. reason is QUrl's errorString when the result is not valid.
func userURL(s string) (u *url.URL, reason string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, ""
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasPrefix(s, "~") {
		return &url.URL{Scheme: "file", Path: path.Clean(s)}, ""
	}
	if len(s) > 2 && s[1] == ':' && (s[2] == '\\' || s[2] == '/') {
		return &url.URL{Scheme: "file", Path: "/" + strings.ReplaceAll(s, "\\", "/")}, "" // C:\...
	}
	if !schemeRE.MatchString(s) || hostPort(s) {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, ue.Err.Error()
		}
		return nil, err.Error()
	}
	return u, ""
}

// hostPort: "localhost:8080" is a host and a port, not a scheme.
func hostPort(s string) bool {
	_, rest, _ := strings.Cut(s, ":")
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	_, err := strconv.Atoi(rest[:end])
	return end > 0 && err == nil
}

func httpScheme(u *url.URL) bool {
	return strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")
}

// isStr is lua_isstring: a string or a number.
func isStr(v glua.LValue) bool {
	switch v.(type) {
	case glua.LString, glua.LNumber:
		return true
	}
	return false
}

// httpHeaders is validateHttpHeaders: nil, or a table of string names and values.
func httpHeaders(L *glua.LState, fn string, n int) map[string]string {
	switch t := L.Get(n).(type) {
	case *glua.LNilType:
		return nil
	case *glua.LTable:
		h := map[string]string{}
		t.ForEach(func(k, v glua.LValue) {
			ks, ok := k.(glua.LString)
			if !ok {
				L.RaiseError("%s: bad argument #%d type (custom header names must be strings, got %s)", fn, n, k.Type().String())
			}
			vs, ok := v.(glua.LString)
			if !ok {
				L.RaiseError("%s: bad argument #%d type (custom header \"%s\" must have a string value, got %s)", fn, n, string(ks), v.Type().String())
			}
			h[string(ks)] = string(vs)
		})
		return h
	default:
		L.RaiseError("%s: bad argument #%d type (headers as a table expected, got %s!)", fn, n, L.Get(n).Type().String())
	}
	return nil
}

// withUserAgent adds Mudlet's User-Agent unless the script gave one.
func withUserAgent(h map[string]string) map[string]string {
	out := map[string]string{}
	ua := true
	for k, v := range h {
		out[k] = v
		if strings.EqualFold(k, "User-Agent") {
			ua = false
		}
	}
	if ua {
		out["User-Agent"] = mudletUserAgent
	}
	return out
}

func (m *Layer) installHTTP() {
	m.fn("getHTTP", func(L *glua.LState) int {
		raw := strArg(L, "getHTTP", 1, "remote url")
		h := httpHeaders(L, "getHTTP", 2)
		u, ok := m.checkHTTPURL(L, raw, "")
		if !ok {
			return 2
		}
		return m.startHTTP(L, verbGet, "", fetch.Request{URL: u.String(), Header: withUserAgent(h)})
	})
	m.fn("deleteHTTP", func(L *glua.LState) int {
		raw := strArg(L, "deleteHTTP", 1, "remote url")
		h := httpHeaders(L, "deleteHTTP", 2)
		u, ok := m.checkHTTPURL(L, raw, "")
		if !ok {
			return 2
		}
		return m.startHTTP(L, verbDelete, "DELETE", fetch.Request{Method: "DELETE", URL: u.String(), Header: withUserAgent(h)})
	})
	m.fn("postHTTP", func(L *glua.LState) int { return m.performHTTP(L, "postHTTP", 0, verbPost, "POST") })
	m.fn("putHTTP", func(L *glua.LState) int { return m.performHTTP(L, "putHTTP", 0, verbPut, "PUT") })
	m.fn("customHTTP", func(L *glua.LState) int {
		method := strArg(L, "customHTTP", 1, "http method")
		return m.performHTTP(L, "customHTTP", 1, verbCustom, method)
	})
	m.fn("downloadFile", func(L *glua.LState) int { return m.downloadFile(L) })
}

// checkHTTPURL is the url checks of getHTTP and performHttpRequest (dot: their messages' end).
func (m *Layer) checkHTTPURL(L *glua.LState, raw, dot string) (*url.URL, bool) {
	u, reason := userURL(raw)
	if u == nil {
		warn(L, false, "url is invalid, reason: %s%s", reason, dot)
		return nil, false
	}
	if !httpScheme(u) {
		warn(L, false, "url is invalid, reason: unsupported scheme '%s', only http and https are allowed%s", u.Scheme, dot)
		return nil, false
	}
	return u, true
}

// performHTTP is performHttpRequest: postHTTP, putHTTP (pos 0) and customHTTP (pos 1).
func (m *Layer) performHTTP(L *glua.LState, fn string, pos int, verb httpVerb, method string) int {
	if !isStr(L.Get(pos+1)) && !isStr(L.Get(pos+4)) {
		L.RaiseError("%s: bad argument #%d type (data to send as string expected, got %s!)", fn, pos+1, L.Get(pos+1).Type().String())
	}
	raw := strArg(L, fn, pos+2, "remote url")
	h := httpHeaders(L, fn, pos+3)
	if v := L.Get(pos + 4); !isStr(v) && v != glua.LNil {
		L.RaiseError("%s: bad argument #%d type (file to send as string location expected, got %s!)", fn, pos+4, v.Type().String())
	}
	var data []byte
	if v := L.Get(pos + 1); isStr(v) {
		data = []byte(v.String())
	}
	file := ""
	if v := L.Get(pos + 4); isStr(v) {
		file = v.String()
	}
	u, ok := m.checkHTTPURL(L, raw, ".")
	if !ok {
		return 2
	}
	if file != "" {
		b, err := m.readFile(file)
		if err != nil {
			return warn(L, false, "couldn't open '%s', is the location correct and do you have permissions to it?", file)
		}
		if len(b) > 0 {
			data = b
		}
	}
	if data == nil {
		data = []byte{}
	}
	return m.startHTTP(L, verb, method, fetch.Request{Method: method, URL: u.String(), Header: withUserAgent(h), Body: data})
}

// startHTTP issues req and answers true and the url; the outcome is raised later.
func (m *Layer) startHTTP(L *glua.LState, verb httpVerb, method string, req fetch.Request) int {
	world, gen := m.opts.World, m.gen
	m.r.HTTP(world, m.owner(), req, nil, func(resp fetch.Response, err error) {
		if m.gen != gen || !m.ok() {
			return
		}
		m.raiseHTTP(world, verb, method, req.URL, resp, err)
	})
	return pushTrueURL(L, req.URL)
}

// httpError is reply->errorString(): Qt's wording for an HTTP error status and a refused
// connection, else what failed.
func httpError(reqURL string, resp fetch.Response, err error) string {
	if err == nil {
		r := resp.Reason
		if r == "" {
			r = strconv.Itoa(resp.Status)
		}
		return "Error transferring " + reqURL + " - server replied: " + r
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "Connection refused"
	}
	return strings.TrimPrefix(err.Error(), "fetch: ")
}

// raiseHTTP is slot_httpRequestFinished and handleHttpOK for the verbs other than downloads.
func (m *Layer) raiseHTTP(world string, verb httpVerb, method, reqURL string, resp fetch.Response, err error) {
	L := m.L
	at := resp.URL
	if at == "" {
		at = reqURL
	}
	tbl := lua.HTTPResponseTable(L, resp, false)
	ev := verbEvent[verb]
	if err != nil || resp.Status >= 400 {
		args := []glua.LValue{glua.LString(httpError(reqURL, resp, err)), glua.LString(at)}
		if verb == verbCustom {
			args = append(args, glua.LString(method))
		}
		args = append(args, tbl, glua.LString(resp.Body))
		m.raise(world, ev+"Error", args...)
		return
	}
	args := []glua.LValue{glua.LString(at), glua.LString(resp.Body)}
	if verb == verbCustom {
		args = append(args, glua.LString(method))
	}
	m.raise(world, ev+"Done", append(args, tbl)...)
}

// downloadFile(localFile, url): an http(s) download, or a copy of a local file, into localFile.
func (m *Layer) downloadFile(L *glua.LState) int {
	local := strArg(L, "downloadFile", 1, "local filename")
	raw := strArg(L, "downloadFile", 2, "remote url")
	u, reason := userURL(raw)
	if u == nil {
		return warn(L, false, "url is invalid, reason: %s", reason)
	}
	isFile := strings.EqualFold(u.Scheme, "file")
	if !httpScheme(u) && !isFile {
		return warn(L, false, "url is invalid, reason: unsupported scheme '%s', only http, https and file are allowed", u.Scheme)
	}
	if isFile && u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return warn(L, false, "url is invalid, reason: file url names host '%s', only local files are allowed", u.Host)
	}
	if isFile && strings.HasPrefix(strings.ReplaceAll(u.Path, "\\", "/"), "//") {
		return warn(L, false, "url is invalid, reason: file url names a network path '%s', only local files are allowed", u.Path)
	}
	world, gen := m.opts.World, m.gen
	owner := m.owner()
	shown := u.String()
	live := func() bool { return m.gen == gen && m.ok() }
	// both paths are resolved now, under the calling script's folder rule: a destination outside
	// the Mudlet home is never downloaded to
	dst, drel, derr := m.resolveW(local)
	if derr != nil {
		reason := derr.Error()
		m.r.Host().Schedule(0, func() {
			if live() {
				m.raise(world, "sysDownloadError", glua.LString("Couldn't save to the destination file"), glua.LString(local),
					glua.LString(local+": "+reason), lua.HTTPResponseTable(m.L, fetch.Response{}, false))
			}
		})
		return pushTrueURL(L, shown)
	}
	progress := func(p fetch.Progress) {
		if !live() {
			return
		}
		var total glua.LValue = glua.LNil
		if p.Total >= 0 {
			total = glua.LNumber(p.Total)
		}
		m.raise(world, "sysDownloadFileProgress", glua.LString(raw), glua.LNumber(p.Got), total)
	}
	done := func(resp fetch.Response, err error) {
		if live() {
			m.finishDownload(world, local, shown, dst, drel, resp, err)
		}
	}
	if isFile {
		// a local copy: read through the sandbox, like io.open
		src := u.Path
		from, srel, serr := m.resolve(src)
		m.r.Host().Schedule(0, func() {
			if !live() {
				return
			}
			var b []byte
			err := serr
			if err == nil {
				b, err = from.ReadFile(srel)
			}
			if err != nil {
				done(fetch.Response{URL: shown}, fmt.Errorf("Error opening %s: %s", src, fileReason(err)))
				return
			}
			progress(fetch.Progress{Got: int64(len(b)), Total: int64(len(b))})
			done(fetch.Response{URL: shown, Body: b}, nil)
		})
		return pushTrueURL(L, shown)
	}
	m.r.HTTP(world, owner, fetch.Request{URL: shown, Header: withUserAgent(nil)}, progress, done)
	return pushTrueURL(L, shown)
}

func pushTrueURL(L *glua.LState, u string) int {
	L.Push(glua.LTrue)
	L.Push(glua.LString(u))
	return 2
}

func fileReason(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "No such file or directory"
	case errors.Is(err, fs.ErrPermission):
		return "Permission denied"
	}
	return err.Error()
}

// finishDownload is handleHttpOK's and slot_httpRequestFinished's download arm.
func (m *Layer) finishDownload(world, local, reqURL string, f vfs.FS, rel string, resp fetch.Response, err error) {
	L := m.L
	at := resp.URL
	if at == "" {
		at = reqURL
	}
	tbl := lua.HTTPResponseTable(L, resp, false)
	if err != nil || resp.Status >= 400 {
		m.raise(world, "sysDownloadError", glua.LString(httpError(reqURL, resp, err)), glua.LString(local), glua.LString(at),
			tbl, glua.LString(resp.Body))
		return
	}
	saveErr := func(reason string) {
		m.raise(world, "sysDownloadError", glua.LString("Couldn't save to the destination file"), glua.LString(local),
			glua.LString(reason), tbl)
	}
	// QSaveFile: the file appears whole or not at all; its folder must exist
	if dir := path.Dir(rel); dir != "." {
		if st, serr := f.Stat(dir); serr != nil || !st.IsDir() {
			saveErr("Couldn't open the destination file for writing (permission errors?)")
			return
		}
	}
	tmp := rel + ".wpmu-download"
	if werr := f.WriteFile(tmp, resp.Body); werr != nil {
		_ = f.Remove(tmp)
		if errors.Is(werr, vfs.ErrTooLarge) {
			saveErr("Couldn't write downloaded content into the destination file")
		} else {
			saveErr("Couldn't open the destination file for writing (permission errors?)")
		}
		return
	}
	if rnerr := f.Rename(tmp, rel); rnerr != nil {
		_ = f.Remove(tmp)
		saveErr(rnerr.Error())
		return
	}
	m.raise(world, "sysDownloadDone", glua.LString(local), glua.LNumber(len(resp.Body)), tbl)
}
