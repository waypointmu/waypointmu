// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// RegistrySource is a verified release of a registry package, to be copied into a folder; nothing is
// installed. Call it off the loop.
func (e *Engine) RegistrySource(id string) (mpkg.SourceRelease, error) {
	ctx, cancel := context.WithTimeout(context.Background(), registryWait)
	defer cancel()
	id = strings.TrimSpace(id)
	if id == "" {
		return mpkg.SourceRelease{}, errNoRegistryItem
	}
	var m *mpkg.Manager
	if err := e.Do(func() { m = e.pkgManager() }); err != nil {
		return mpkg.SourceRelease{}, err
	}
	v, err := m.RegistrySource(ctx, id)
	switch {
	case err == nil:
		return v, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return v, errors.New("the package registry did not answer in time; check the connection and try again")
	case errors.Is(err, mpkg.ErrNotListed):
		return v, errNoRegistryItem
	}
	return v, fmt.Errorf("cannot read %s from the package registry: %w", id, err)
}
