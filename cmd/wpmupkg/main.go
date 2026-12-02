// SPDX-License-Identifier: GPL-3.0-or-later

// Command wpmupkg manages WaypointMU package signing (docs/design/11-package-repository.md).
//
//	wpmupkg keygen -id ID -out FILE      new ed25519 key: private key to FILE (0600), public key printed
//	wpmupkg pub    -key FILE             print the public key of a private key file
//	wpmupkg sign   -key FILE -id ID PATH write PATH.sig: {"alg":"ed25519","key":ID,"sig":...} over PATH's exact bytes
//	wpmupkg verify -pub B64 PATH         check PATH against PATH.sig
//	wpmupkg pack   -id ID -version V -kind KIND [-lang L] [-licence L] [-repo R] [-commit C] -out FILE DIR
//	                                     pack DIR into a .wpk (tar+zstd, manifest.json first); prints its sha256 and size
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/pkg"
)

// Sig is the detached signature file, the same shape as CMCP 0.2's sig field.
type Sig struct {
	Alg string `json:"alg"`
	Key string `json:"key"`
	Sig string `json:"sig"`
}

const usage = "usage: wpmupkg keygen|pub|sign|verify (see the package documentation)"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "wpmupkg:", err)
		os.Exit(1)
	}
}

func run(cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	id := fs.String("id", "", "key id")
	out := fs.String("out", "", "private key file to write")
	keyFile := fs.String("key", "", "private key file")
	pub := fs.String("pub", "", "public key, base64")
	version := fs.String("version", "", "package version")
	kind := fs.String("kind", "", "library, extension or world-package")
	lang := fs.String("lang", "", "js, lua or tf")
	licence := fs.String("licence", "", "licence identifier")
	repo := fs.String("repo", "", "source repository")
	commit := fs.String("commit", "", "source commit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch cmd {
	case "keygen":
		if *id == "" || *out == "" {
			return errors.New("keygen needs -id and -out")
		}
		p, k, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(base64.StdEncoding.EncodeToString(k.Seed()) + "\n"); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		fmt.Printf("{\"id\":%q,\"ed25519\":%q}\n", *id, base64.StdEncoding.EncodeToString(p))
	case "pub":
		k, err := loadKey(*keyFile)
		if err != nil {
			return err
		}
		fmt.Println(base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey)))
	case "sign":
		if *id == "" || fs.NArg() != 1 {
			return errors.New("sign needs -key, -id and one file")
		}
		k, err := loadKey(*keyFile)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(fs.Arg(0))
		if err != nil {
			return err
		}
		b, _ := json.Marshal(Sig{Alg: "ed25519", Key: *id, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(k, data))})
		return os.WriteFile(fs.Arg(0)+".sig", append(b, '\n'), 0o644)
	case "pack":
		if *id == "" || *version == "" || *kind == "" || *out == "" || fs.NArg() != 1 {
			return errors.New("pack needs -id, -version, -kind, -out and one directory")
		}
		m := pkg.WPKManifest{ID: *id, Version: *version, Kind: *kind, Lang: *lang, Licence: *licence}
		if *repo != "" || *commit != "" {
			m.Source = &pkg.Source{Repo: *repo, Commit: *commit}
		}
		data, _, err := pkg.Pack(fs.Arg(0), m)
		if err != nil {
			return err
		}
		if err := os.WriteFile(*out, data, 0o644); err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		fmt.Printf("{\"sha256\":%q,\"size\":%d}\n", hex.EncodeToString(sum[:]), len(data))
	case "verify":
		if *pub == "" || fs.NArg() != 1 {
			return errors.New("verify needs -pub and one file")
		}
		return verify(*pub, fs.Arg(0))
	default:
		return errors.New(usage)
	}
	return nil
}

func loadKey(path string) (ed25519.PrivateKey, error) {
	if path == "" {
		return nil, errors.New("-key is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("not an ed25519 key file")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func verify(pubB64, path string) error {
	p, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(p) != ed25519.PublicKeySize {
		return errors.New("bad public key")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path + ".sig")
	if err != nil {
		return err
	}
	var s Sig
	if err := json.Unmarshal(raw, &s); err != nil || s.Alg != "ed25519" {
		return errors.New("bad signature file")
	}
	sig, err := base64.StdEncoding.DecodeString(s.Sig)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(p), data, sig) {
		return errors.New("signature does not verify")
	}
	fmt.Println("ok:", path, "signed by", s.Key)
	return nil
}

func pubOf(k ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
}
