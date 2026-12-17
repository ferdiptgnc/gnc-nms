package vendor

import (
	"context"

	"gncnms/internal/snmpx"
)

type generic struct{ base }

func (g generic) Identify(ctx context.Context, c snmpx.Client, sys System) Identity {
	return g.identifyEntity(ctx, c, sys)
}

func (g generic) Health(ctx context.Context, c snmpx.Client) []Reading {
	return append(hostCPU(ctx, c), hostMemory(ctx, c)...)
}
