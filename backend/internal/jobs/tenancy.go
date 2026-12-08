package jobs

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"github.com/securepatrol/backend/internal/config"
	"github.com/securepatrol/backend/internal/metrics"
	"github.com/securepatrol/backend/internal/repository"
)

// tenancyEvery re-reads the client-company data, so the metric follows a
// correction made in the database without a restart.
const tenancyEvery = 5 * time.Minute

// CheckTenancy logs every stored value that breaks the client-company rules
// (TAQ-25), sets sp_tenancy_errors and returns how many there are. It never
// stops the process: that would stop SOS for every client, and access fails
// closed for the affected users.
func CheckTenancy(ctx context.Context, db repository.DBTX, cfg *config.Config, log zerolog.Logger) int {
	problems, err := repository.TenancyProblems(ctx, db, cfg.VendorRealm, cfg.KeycloakRealms)
	if err != nil {
		log.Warn().Err(err).Msg("could not check the client company data")
		return 0
	}
	for _, p := range problems {
		log.Error().Str("problem", p).Msg("client company data is inconsistent; check VENDOR_REALM and KEYCLOAK_REALMS (runbook: client companies)")
	}
	metrics.TenancyErrors.Set(float64(len(problems)))
	return len(problems)
}

// WatchTenancy runs CheckTenancy now and then until ctx ends.
func WatchTenancy(ctx context.Context, db repository.DBTX, cfg *config.Config, log zerolog.Logger) {
	t := time.NewTicker(tenancyEvery)
	defer t.Stop()
	for {
		CheckTenancy(ctx, db, cfg, log)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
