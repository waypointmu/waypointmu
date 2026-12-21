// SPDX-License-Identifier: GPL-3.0-or-later

package fetch

import (
	"errors"
	"fmt"
	"net/url"
)

// DownloadMax caps a wpmu.http.download body (both languages): 64 MiB. A larger response fails,
// and nothing is written.
const DownloadMax = 64 << 20

// DownloadRequest is the request a download of raw makes, and the host it is for (the net
// permission is asked for that host). Only http and https URLs are downloaded; the request carries
// DownloadMax as its size cap.
func DownloadRequest(raw string) (Request, string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return Request{}, "", errors.New("http.download: only http and https URLs")
	}
	return Request{URL: raw, MaxSize: DownloadMax}, u.Hostname(), nil
}

// DownloadAnswer is a download's answer checked: an error passes through, and so does a status
// that is not 2xx, as an error. A download that returns an error writes nothing.
func DownloadAnswer(res Response, err error) error {
	if err != nil {
		return err
	}
	if !res.OK() {
		return fmt.Errorf("http.download: the server answered %d", res.Status)
	}
	return nil
}
