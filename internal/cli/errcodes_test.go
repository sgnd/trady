package cli

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/store"
)

func TestErrorCatalogueFollowsKomando(t *testing.T) {
	for _, p := range checkCodes(errorCodes) {
		t.Error(p)
	}
}

func TestCheckCodesCatches(t *testing.T) {
	cases := []struct {
		row  errorCode
		want string
	}{
		{errorCode{"ENGINE_MISSING", out.ExitPolicy, "m", "h"}, "its outcome gives exit 3"},
		{errorCode{"SOURCE_EXISTS", out.ExitError, "m", "h"}, "its outcome gives exit 8"},
		{errorCode{"RUN_WAIT_TIMEOUT", out.ExitError, "m", "h"}, "its outcome gives exit 7"},
		{errorCode{"STORE_LOCKED", out.ExitPolicy, "m", "h"}, "its outcome gives exit 1"},
		{errorCode{"NotFound", out.ExitNotFound, "m", "h"}, "upper-case words"},
		{errorCode{"USAGE", out.ExitError, "m", "h"}, "gives exit 2"},
		{errorCode{"X_FAILED", out.ExitError, "", "h"}, "no meaning"},
	}
	for _, c := range cases {
		got := strings.Join(checkCodes([]errorCode{c.row}), "\n")
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: problems %q, want one with %q", c.row.Code, got, c.want)
		}
	}
}

// The codes package out makes itself carry the catalogue's hints.
func TestOutCodesMatchTheCatalogue(t *testing.T) {
	var b bytes.Buffer
	p := &out.Printer{Out: &b, Err: &b, Format: "text"}
	for _, err := range []error{errors.New("x"), out.Usage("x"), out.NeedsPerson("x")} {
		b.Reset()
		code := p.Fail(err)
		var row errorCode
		for _, r := range errorCodes {
			if strings.HasPrefix(b.String(), r.Code+":") {
				row = r
			}
		}
		if row.Code == "" || row.Exit != code || !strings.Contains(b.String(), "hint: "+row.Hint) {
			t.Errorf("%v printed %q with exit %d; the catalogue says %+v", err, b.String(), code, row)
		}
	}
}

func TestStoreErrorsGetTheirCodes(t *testing.T) {
	cases := map[error]string{
		fmt.Errorf("x: %w", store.ErrLocked):                           codeStoreLocked,
		fmt.Errorf("x: %w", store.ErrKey):                              codeStoreKeyFailed,
		sealdb.ErrWrongKey:                                             codeStoreKeyFailed,
		fmt.Errorf("x: %w", store.ErrNewerStore):                       codeStoreNewer,
		sealdb.ErrNewerFormat:                                          codeStoreNewer,
		inventory.ErrUpgrade:                                           codeStoreMigrationFailed,
		fmt.Errorf("x: %w", store.ErrBusy):                             codeStoreBusy,
		fmt.Errorf("%w (x)", store.ErrKeyExists):                       codeStoreKeyExists,
		store.ErrPassphraseForm:                                        codeStorePassphraseInvalid,
		fmt.Errorf("x: %w", sealdb.ErrTampered):                        codeStoreDamaged,
		fmt.Errorf("%w: %w", inventory.ErrUpgrade, sealdb.ErrTampered): codeStoreDamaged,
	}
	for err, want := range cases {
		var e *out.Error
		if !errors.As(storeErr(err), &e) || e.Code != want || e.Exit != catalog[want].Exit {
			t.Errorf("%v: got %v, want %s", err, storeErr(err), want)
		}
	}
	if e, ok := sourceErr("ep1", sealdb.ErrNotFound).(*out.Error); !ok || e.Code != codeSourceNotFound || e.Message != `no recording named "ep1"` {
		t.Errorf("sourceErr: %v", e)
	}
}
