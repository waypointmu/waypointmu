// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/ui/img"
)

// The network and host-plumbing calls: wpmu.http.*, wpmu.fetch, wpmu.media.*, wpmu.sleep,
// wpmu.perm.request, wpmu.tf.eval, wpmu.session.capture and wpmu.ui.imageInfo. One handler each;
// the engines give the services through Hosts (HTTP, Fetch, Media, Capture, TF, PermRequest).

// MediaMaxFileBytes caps the bytes of a package's own file handed to the player.
const MediaMaxFileBytes = 8 << 20

// MediaRequest is one sound to play: URL (an https address the net permission allows) or Data (a
// file of the package's own, with its MIME type), never both.
type MediaRequest struct {
	URL    string
	Data   []byte
	MIME   string
	Volume float64 // 0..1
	Loop   bool
}

// MediaHost plays sounds. Play blocks until the sound has started (or failed) and returns the
// host's handle for it; it is called off the loop.
type MediaHost interface {
	Play(world string, req MediaRequest) (handle string, err error)
	Stop(world, handle string) error
}

var mediaMIME = map[string]string{
	".wav": "audio/wav", ".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".opus": "audio/ogg", ".m4a": "audio/mp4", ".flac": "audio/flac", ".webm": "audio/webm",
}

// HTTPFunc runs a request for the caller (its engine has checked the owner's net permission).
type HTTPFunc func(req fetch.Request, done func(fetch.Response, error))

// FetchFunc is the cached, hash-checked fetch of the client (nil: use HTTP).
type FetchFunc func(url string, o fetch.Options, done func(fetch.Result, error))

// CaptureFunc is a quiet read on world's session for the caller.
type CaptureFunc func(world string, cmds []string, o session.CaptureOptions, done func([]line.Line, error))

// sleepFor is the wait a script asked for in ms, bounded to a day.
func sleepFor(ms float64) time.Duration {
	if ms != ms || ms < 0 {
		ms = 0
	}
	return time.Duration(min(ms, float64(24*time.Hour/time.Millisecond)) * float64(time.Millisecond))
}

func netCheck(c Ctx, raw string) error {
	if u, err := url.Parse(raw); err == nil {
		return c.Check("net:" + u.Hostname())
	}
	return nil
}

func httpOf(c Ctx) (HTTPFunc, error) {
	if f := c.Hosts().HTTP; f != nil {
		return f, nil
	}
	return nil, fetch.ErrUnavailable
}

func optMap(a Args, i int) map[string]any {
	m, _ := a.at(i).(map[string]any)
	return m
}

func mapStr(m map[string]any, k string) string  { s, _ := m[k].(string); return s }
func mapNum(m map[string]any, k string) float64 { f, _ := m[k].(float64); return f }

// RunCapture runs a quiet read: cmds is a string or an array of strings, o the options object
// {timeout (ms), accept, reject, visible, marker, color}. With color the answer is one list of
// styled runs per line instead of strings. Used by session.capture and sessions.capture.
func RunCapture(host CaptureFunc, world string, cmds, o any, done func(any, error)) {
	var list []string
	switch v := cmds.(type) {
	case string:
		list = []string{v}
	case []any:
		for _, x := range v {
			s, ok := x.(string)
			if !ok {
				done(nil, errors.New("capture: a command or an array of commands expected"))
				return
			}
			list = append(list, s)
		}
	default:
		done(nil, errors.New("capture: a command or an array of commands expected"))
		return
	}
	var opts session.CaptureOptions
	switch m := o.(type) {
	case nil:
	case map[string]any:
		opts = session.CaptureOptions{Timeout: time.Duration(mapNum(m, "timeout") * float64(time.Millisecond)), Accept: mapStr(m, "accept"),
			Reject: mapStr(m, "reject"), Marker: mapStr(m, "marker")}
		opts.Color, _ = m["color"].(bool)
		opts.Visible, _ = m["visible"].(bool)
	default:
		done(nil, errors.New("capture: options: an object expected"))
		return
	}
	if host == nil {
		done(nil, errors.New("capture is not available in this client"))
		return
	}
	host(world, list, opts, func(ls []line.Line, err error) {
		switch {
		case err != nil:
			done(nil, err)
		case opts.Color:
			done(session.CaptureSpans(ls), nil)
		default:
			done(session.CaptureTexts(ls), nil)
		}
	})
}

func init() {
	Register(
		&Entry{Path: "http.request", Kind: Async, Params: []Param{{Name: "url", Type: "string"}, {Name: "opts", Type: "object", Optional: true}}, Result: "object",
			Tier: Shaped, Shapes: []string{"options", "callback"}, LuaAliases: []string{"http.fetch"},
			PermDoc: "net:<host> (asked once per host)",
			Doc:     "Sends an HTTP request through the client's gate and answers {status, reason, url, ok, headers, cookies, text}; any status is an answer (a 404 is not an error). opts: {method, headers, body, bodyBase64, maxSize}. Lua may pass a callback as the last argument or wait for the answer (it also holds `body`, the old name of `text`).",
			Forms:   map[string]string{"lua": "wpmu.http.request(url, opts, callback) or response, err = wpmu.http.request(url, opts)"},
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				o := optMap(a, 1)
				if err := netCheck(c, a.Str(0)); err != nil {
					done(nil, err)
					return
				}
				req := fetch.Request{URL: a.Str(0), Method: mapStr(o, "method"), MaxSize: int64(mapNum(o, "maxSize"))}
				if hs, ok := o["headers"].(map[string]any); ok {
					req.Header = map[string]string{}
					for k, v := range hs {
						s, ok := v.(string)
						if !ok {
							done(nil, errors.New("http.request: headers: names and values must be strings"))
							return
						}
						req.Header[k] = s
					}
				} else if o["headers"] != nil {
					done(nil, errors.New("http.request: headers must be an object"))
					return
				}
				if b := mapStr(o, "body"); b != "" {
					req.Body = []byte(b)
				}
				if b64 := mapStr(o, "bodyBase64"); b64 != "" {
					b, err := base64.StdEncoding.DecodeString(b64)
					if err != nil || len(b) > 16<<20 {
						done(nil, errors.New("http.request: invalid bodyBase64"))
						return
					}
					req.Body = b
				}
				h, err := httpOf(c)
				if err != nil {
					done(nil, err)
					return
				}
				lua := c.Language() == "lua"
				h(req, func(res fetch.Response, err error) {
					if err != nil {
						done(nil, err)
						return
					}
					hdr := map[string]string{}
					for _, x := range res.Headers {
						hdr[x.Name] = x.Value
					}
					out := map[string]any{"status": res.Status, "reason": res.Reason, "url": res.URL, "ok": res.OK(),
						"headers": hdr, "cookies": res.Cookies, "text": string(res.Body)}
					if lua {
						out["body"] = out["text"]
					}
					done(out, nil)
				})
			}},
		&Entry{Path: "http.download", Kind: Async, Params: []Param{{Name: "url", Type: "string"}, {Name: "path", Type: "string"}}, Result: "object",
			PermDoc: "net:<host>",
			Doc:     "Downloads a 2xx answer (http or https, 64 MiB at most) into a file of the package's own folder; answers {status, url, size}. A non-2xx answer or a failed request writes nothing.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				req, host, err := fetch.DownloadRequest(a.Str(0))
				if err != nil {
					done(nil, err)
					return
				}
				if err := c.Check("net:" + host); err != nil {
					done(nil, err)
					return
				}
				fsys, rel, err := fsOf(c, a.Str(1), true)
				if err != nil {
					done(nil, err)
					return
				}
				h, err := httpOf(c)
				if err != nil {
					done(nil, err)
					return
				}
				h(req, func(res fetch.Response, err error) {
					if err := fetch.DownloadAnswer(res, err); err != nil {
						done(nil, err)
						return
					}
					c.Run(func() (any, error) { return nil, fsys.WriteFile(rel, res.Body) }, func(_ any, err error) {
						if err != nil {
							done(nil, err)
							return
						}
						done(map[string]any{"status": res.Status, "url": res.URL, "size": len(res.Body)}, nil)
					})
				})
			}},
		&Entry{Path: "fetch", Kind: Async, Params: []Param{{Name: "url", Type: "string"}, {Name: "opts", Type: "object", Optional: true}}, Result: "object",
			PermDoc: "net:<host>",
			Doc:     "Fetches a file through the client's cache: {text, sha256, fromCache}. opts: {sha256 (the hash the body must have), maxSize}. Where the client has no cache it is a plain GET, checked against sha256.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				raw := a.Str(0)
				u, err := url.Parse(raw)
				if err != nil {
					done(nil, err)
					return
				}
				if err := c.Check("net:" + u.Hostname()); err != nil {
					done(nil, err)
					return
				}
				o := optMap(a, 1)
				opts := fetch.Options{SHA256: mapStr(o, "sha256"), MaxSize: int64(mapNum(o, "maxSize"))}
				finish := func(res fetch.Result, err error) {
					if err != nil {
						done(nil, err)
						return
					}
					done(map[string]any{"text": string(res.Body), "sha256": res.SHA256, "fromCache": res.FromCache}, nil)
				}
				if f := c.Hosts().Fetch; f != nil {
					f(raw, opts, finish)
					return
				}
				h, err := httpOf(c)
				if err != nil {
					done(nil, errors.New("fetch is not available"))
					return
				}
				h(fetch.Request{URL: raw, MaxSize: opts.MaxSize}, func(res fetch.Response, err error) {
					if err == nil && !res.OK() {
						err = fmt.Errorf("fetch: the server answered %d", res.Status)
					}
					if err != nil {
						done(nil, err)
						return
					}
					sum := sha256.Sum256(res.Body)
					hexs := hex.EncodeToString(sum[:])
					if opts.SHA256 != "" && !strings.EqualFold(opts.SHA256, hexs) {
						done(nil, fetch.ErrHash)
						return
					}
					finish(fetch.Result{Body: res.Body, SHA256: hexs}, nil)
				})
			}},
		&Entry{Path: "sleep", Kind: Async, WaitFor: func(a Args) time.Duration { return sleepFor(a.Num(0)) }, Params: []Param{{Name: "ms", Type: "number"}}, Result: "",
			PermDoc: "none",
			Doc:     "Waits ms milliseconds without holding the engine (JS: await it; Lua: the script is suspended).",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				if err := c.Sleep(sleepFor(a.Num(0)), func() { done(nil, nil) }); err != nil {
					done(nil, err)
				}
			}},
		&Entry{Path: "perm.request", Kind: Async, Params: []Param{{Name: "cap", Type: "string"}, {Name: "why", Type: "string", Optional: true}}, Result: "boolean",
			PermDoc: "none (asks the player)",
			Doc:     "Asks the player for a capability and answers whether it was granted; exec:<absolute path> asks for a program on the player's list.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				f := c.Hosts().PermRequest
				if f == nil {
					done(true, nil)
					return
				}
				f(a.Str(0), a.Str(1), func(ok bool) { done(ok, nil) })
			}},
		&Entry{Path: "send", Kind: Sync, Params: []Param{{Name: "text", Type: "string"}, {Name: "world", Type: "string", Optional: true}}, Result: "boolean", Effects: true,
			PermDoc: "the player's own scripts only",
			Doc:     "Sends one line to the game of the script's world, or of the named one, as Lua's wpmu.send does. A package sends with its own input API.",
			Forms:   map[string]string{"lua": "wpmu.send(text, world)"},
			Handler: func(c Ctx, a Args) (any, error) {
				if !c.PlayerScript() {
					return nil, WrapPermission("send is only for the player's own scripts")
				}
				f := c.Hosts().Send
				if f == nil {
					return nil, errors.New("sending is not available in this client")
				}
				world := a.Str(1)
				if world == "" {
					world = c.World()
				}
				if err := f(world, a.Str(0)); err != nil {
					return nil, err
				}
				return true, nil
			}},
		&Entry{Path: "tf.eval", Kind: Sync, Params: []Param{{Name: "code", Type: "string"}}, Result: "", Effects: true,
			PermDoc: "the player's own scripts only",
			Doc:     "Runs one line of TfScript as if the player typed it in the world. TF can do anything the player can type, so only the player's own scripts may call it; packages and extensions may not.",
			Handler: func(c Ctx, a Args) (any, error) {
				if !c.PlayerScript() {
					return nil, WrapPermission("tf.eval is only for the player's own scripts")
				}
				f := c.Hosts().TF
				if f == nil {
					return nil, errors.New("TF is not available")
				}
				return nil, f(c.World(), a.Str(0))
			}},
		&Entry{Path: "media.play", Kind: Async, Params: []Param{{Name: "src", Type: "string"}, {Name: "opts", Type: "object", Optional: true}}, Result: "string",
			Needs:   []string{"media"},
			PermDoc: "media (and net:<host> for an address)",
			Doc:     "Plays a sound: an https address or a sound file of the package's own folder (wav, mp3, ogg, opus, m4a, flac, webm). opts: {volume 0..1, loop}. Answers a handle for media.stop.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				h := c.Hosts().Media
				if h == nil {
					done(nil, errors.New("media is not available in this client"))
					return
				}
				src := strings.TrimSpace(a.Str(0))
				if src == "" {
					done(nil, errors.New("media.play(src, opts): src is empty"))
					return
				}
				o := optMap(a, 1)
				req := MediaRequest{Volume: 1}
				req.Loop, _ = o["loop"].(bool)
				if v, ok := o["volume"].(float64); ok {
					if v < 0 || v > 1 || v != v {
						done(nil, errors.New("media.play: volume must be between 0 and 1"))
						return
					}
					req.Volume = v
				}
				world := c.World()
				played := func(handle string, err error) {
					if err != nil {
						done(nil, err)
						return
					}
					st := c.State()
					set, _ := st["media"].(map[string]bool)
					if set == nil {
						set = map[string]bool{}
						st["media"] = set
					}
					set[handle] = true
					done(handle, nil)
				}
				if u, err := url.Parse(src); err == nil && u.Scheme != "" {
					if u.Scheme != "https" {
						done(nil, errors.New("media.play: only https addresses and the package's own files can be played"))
						return
					}
					if err := c.Check("net:" + u.Hostname()); err != nil {
						done(nil, err)
						return
					}
					req.URL = u.String()
					c.Run(func() (any, error) { return h.Play(world, req) }, func(v any, err error) {
						s, _ := v.(string)
						played(s, err)
					})
					return
				}
				fsys, rel, err := fsOf(c, src, false)
				if err != nil {
					done(nil, err)
					return
				}
				mime := mediaMIME[strings.ToLower(path.Ext(src))]
				if mime == "" {
					done(nil, errors.New("media.play: not a sound file type (wav, mp3, ogg, opus, m4a, flac, webm)"))
					return
				}
				req.MIME = mime
				c.Run(func() (any, error) {
					b, err := fsys.ReadFile(rel)
					if err != nil {
						return "", err
					}
					if len(b) > MediaMaxFileBytes {
						return "", errors.New("media.play: the file is too large to play")
					}
					req.Data = b
					return h.Play(world, req)
				}, func(v any, err error) {
					s, _ := v.(string)
					played(s, err)
				})
			}},
		&Entry{Path: "media.stop", Kind: Sync, Params: []Param{{Name: "handle", Type: "string"}}, Result: "",
			Needs:   []string{"media"},
			PermDoc: "media",
			Doc:     "Stops a sound this package started.",
			Handler: func(c Ctx, a Args) (any, error) {
				h := c.Hosts().Media
				if h == nil {
					return nil, errors.New("media is not available in this client")
				}
				set, _ := c.State()["media"].(map[string]bool)
				if !set[a.Str(0)] {
					return nil, errors.New("media.stop: no such sound")
				}
				delete(set, a.Str(0))
				return nil, h.Stop(c.World(), a.Str(0))
			}},
		&Entry{Path: "session.capture", Kind: Async, Params: []Param{{Name: "cmds", Type: "any"}, {Name: "opts", Type: "object", Optional: true}}, Result: "array",
			PermDoc: "session:capture",
			Doc:     "A quiet read: sends the command(s) and answers the lines between the markers (docs/design/03, \"Capture: quiet reads\"). opts: {timeout (ms), accept, reject, visible, marker, color}; with color each line is a list of styled runs.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				RunCapture(c.Hosts().Capture, c.World(), a.at(0), a.at(1), done)
			}},
		&Entry{Path: "ui.imageInfo", Kind: Async, Params: []Param{{Name: "path", Type: "string"}}, Result: "object",
			PermDoc: "none (own files)",
			Doc:     "Describes an image of the package's own files without decoding its pixels: {format, width, height, frames}. Lua may also pass the image's own bytes (an SVG text).",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				arg := a.Str(0)
				describe := func(b []byte) (any, error) {
					i, err := img.Read(b)
					if err != nil {
						return nil, err
					}
					return map[string]any{"format": i.Format, "width": i.Width, "height": i.Height, "frames": i.Frames}, nil
				}
				if t := strings.TrimSpace(arg); strings.HasPrefix(t, "<") || strings.ContainsAny(arg, "\x00\n") {
					v, err := describe([]byte(arg)) // the bytes themselves
					done(v, err)
					return
				}
				fsys, rel, err := fsOf(c, arg, false)
				if err != nil {
					done(nil, err)
					return
				}
				c.Run(func() (any, error) {
					b, err := fsys.ReadFile(rel)
					if err != nil {
						return nil, err
					}
					return describe(b)
				}, done)
			}},
	)
}
