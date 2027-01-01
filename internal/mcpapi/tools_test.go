package mcpapi_test

import (
	"github.com/eleven-am/nabu/internal/store/storetest"
	"os"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(storetest.Run(m)) }
