package interfaces

import (
	"context"
)

type IGitRepositoryClient interface {
	Initialize(context.Context) error
	Refresh(context.Context) (bool, error)
	Revision(context.Context) (string, error)
	Commit(context.Context) error
	Push(context.Context, string) (bool, error)
	RestoreRemote(context.Context, string) error
	IsSynchronizationCommit(context.Context, string) (bool, error)
}
