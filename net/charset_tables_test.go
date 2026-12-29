// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"testing"
)

// The tables decode exactly as they did before they were generated from Unicode's mapping files: the
// SHA-256 of each table's 128 code points (big endian) as of 2026-12-28.
func TestSingleByteTablesUnchanged(t *testing.T) {
	want := map[string]string{
		"ISO 8859-2":   "73b05e2d3decac58107118856094d0ea4f77b7a5341bce1919c3baa3c3d28db1",
		"ISO 8859-3":   "51198ddc2347c7d7729921710144a1ccf9ae63710cbd4e72c143e72ecace99a8",
		"ISO 8859-4":   "242babab0ca497bc082be71683acbbddc0f6646cfc5a52bf474c7eeb7f408df4",
		"ISO 8859-5":   "4ed7bc72211e3a5b1ba6b5e3e000417f46ecabf5985045e8eb5cea987be36902",
		"ISO 8859-6":   "ebba12f77ba508b0417065a642bc63a48203e275caa53a39ec2f8e406442c6b9",
		"ISO 8859-7":   "4cb74a199772c3a8dc593a57ff260f5c60e1e4d1213836220e3d5cf83b8a3226",
		"ISO 8859-8":   "f643fd0910c09f7a09118362e5dc29af1e38ec9beb069de210633282b1941e76",
		"ISO 8859-9":   "b6f44c70dcabdd469c223ed504389ff32c1ce7ab3f1d690671deac55831070d0",
		"ISO 8859-10":  "49be0839646b10b986fbc9f4e3d3b8c776c115759bef5230076efcb6c982dde4",
		"ISO 8859-11":  "e1606356601afc498d042f9cedb4766926d91ba743e6fd5845633b24a45fc28e",
		"ISO 8859-13":  "ab9d4e09efbebc4c305783b1e8a3eba20f62cf05c60a8bf0847e38bb01def51e",
		"ISO 8859-14":  "e704a36c96db735635df9d5b0dbaa2b974ce8743153166af30a5c4fa7e636df2",
		"ISO 8859-15":  "2d833261a81fcd1590817ad72edfe2bcf172bf59b391530126b97e2b2650183a",
		"ISO 8859-16":  "3f3379d58050f1ad4636560fd60236023de08a3ec38e5dff7baff7155b31518a",
		"CP437":        "04df2e140bee6d807b00e59bf3dd8f3c6fa4ee5d98738499b78e8faff764907b",
		"CP667":        "6043e7ae3554198aeb206020214042177443b101b24d980ddcb96d53d42a4f77",
		"CP737":        "bf902d8cdffe10b3f05b94e8dd956e9908582431cbfa77eef6db27cec20358f7",
		"CP850":        "08a45a65390985e1f66907f1a7c1fdfca33dded49b9f3a986eaa04f61d61a8c2",
		"CP866":        "69ba1615a0c551794dd9a50030fdc54a0842b0943742e604526ba78a2ed43833",
		"CP869":        "f5d727b513ad9585db3df10aa050b42d06a7ff6a8e73f3f1df361e09c19d7b15",
		"CP1162":       "7f9013afd08d9d48d696c37ee3ab8fbdc680b0bc3bff2efbaa5d7dbc13e86a3b",
		"KOI8-R":       "705b4026e71ef5f78ddf18a60b23d165dc98f861c6bd4ef7bddebf90fa0b9d1d",
		"KOI8-U":       "ec7c5a58a63d2c069fd1ee954e21f441e18b21704324b965a2555088ea285132",
		"MACINTOSH":    "79f8ffb1e032f1ca9b2e14bb2eb56edb3040799f6db443635aa5b88358030602",
		"WINDOWS-1250": "b057c2e45c437fc49b398d768f06cec6daf93f1e8fbfb682db0f5e4fc9b6730a",
		"WINDOWS-1251": "38a56eb83792fcaba46143a5f34f7088658590fb31c61ec9fbc016f453930c9b",
		"WINDOWS-1252": "398f4b5655ff8294721d2942892a5cf1ec4bb5746601e85fdea53fee6bb8d424",
		"WINDOWS-1253": "741887147ec9f720e4e584b0d5d104d53ef4439668c6dac081368b5ed613a0d5",
		"WINDOWS-1254": "77fec8f197a2c25c178d453953904eb8ca7d2c702e34baafbab0bc5d44d68280",
		"WINDOWS-1255": "2dcc2c4ab1281e0d9e3f38926ec482165bdf23974ba0402039e59350bb087662",
		"WINDOWS-1256": "71cdd13e624ba712a83a91410161b03f29d408065877e1adb96c5eea3bd29f21",
		"WINDOWS-1257": "b980f3ad0c2794196abcbdd4f9b2219a05f066cba7e073eccc83a51e81469a73",
		"WINDOWS-1258": "f7e525d95200208ca019e97d0a225435f0c5d4becf76da4be3bc7ffcc7925d1a",
		"MEDIEVIA":     "61d4e4f8169972fa92c60525b2b7315ad6dce0250f7275d234483608d0be9058",
	}
	names := []string{"CP1162", "CP437", "CP667", "CP737", "CP850", "CP866", "CP869", "ISO 8859-10", "ISO 8859-11", "ISO 8859-13", "ISO 8859-14", "ISO 8859-15", "ISO 8859-16", "ISO 8859-2", "ISO 8859-3", "ISO 8859-4", "ISO 8859-5", "ISO 8859-6", "ISO 8859-7", "ISO 8859-8", "ISO 8859-9", "KOI8-R", "KOI8-U", "MACINTOSH", "MEDIEVIA", "WINDOWS-1250", "WINDOWS-1251", "WINDOWS-1252", "WINDOWS-1253", "WINDOWS-1254", "WINDOWS-1255", "WINDOWS-1256", "WINDOWS-1257", "WINDOWS-1258"}
	if !slices.Equal(singleByteNames, names) {
		t.Errorf("names: %v", singleByteNames)
	}
	if len(singleByteTables) != len(want) {
		t.Errorf("%d tables, want %d", len(singleByteTables), len(want))
	}
	for name, sum := range want {
		table := singleByteTables[name]
		if table == nil {
			t.Errorf("%s is missing", name)
			continue
		}
		var b []byte
		for _, r := range table {
			b = binary.BigEndian.AppendUint32(b, uint32(r))
		}
		if got := sha256.Sum256(b); hex.EncodeToString(got[:]) != sum {
			t.Errorf("%s decodes differently", name)
		}
	}
}
