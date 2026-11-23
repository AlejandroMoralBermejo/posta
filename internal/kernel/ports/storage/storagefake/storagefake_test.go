package storagefake_test

import (
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagefake"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagetest"
)

func TestConformance(t *testing.T) {
	storagetest.Run(t, func(_ *testing.T, now func() time.Time) storage.Storage {
		return storagefake.New(now)
	})
}
