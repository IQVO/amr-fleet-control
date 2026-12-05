package postgres

import "github.com/IQVO/amr-fleet-control/internal/application/ports"

// Closures is the area closures' port.
var _ ports.Closures = (*Closures)(nil)
