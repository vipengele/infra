// Package postgresql renders the database servers and databases of a manifest.
package postgresql

import (
	"context"

	"go.vipengele.org/infra/v6/internal/kube"
)

// Render is the component of PostgreSQL, which manages no kind.
func Render(context.Context, kube.Input) (kube.Result, error) {
	return kube.Result{}, nil
}
