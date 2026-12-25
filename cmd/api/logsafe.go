package main

import (
	"github.com/IQVO/amr-fleet-control/internal/application/errdesc"
)

// sanitizeErr is an error's text for a log line, without the values it quotes.
func sanitizeErr(err error) string {
	return errdesc.Describe(err)
}
