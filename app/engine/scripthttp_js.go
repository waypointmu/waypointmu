// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"fmt"

	"github.com/waypointmu/waypointmu/tfe"
)

func (e *Engine) scriptHTTP(tfe.OpRequest) error {
	return fmt.Errorf("op_http in the browser: %w", tfe.ErrNotSupported)
}
