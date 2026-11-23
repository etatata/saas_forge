package billingstore

import (
	"reflect"
	"testing"
)

func TestBillingConstructorAcceptsOnlyTransactionCapability(t *testing.T) {
	typ := reflect.TypeOf(NewService).In(0)
	if typ.Kind() != reflect.Interface {
		t.Fatalf("constructor still requires concrete identity service: %v", typ)
	}
	if typ.NumMethod() != 1 || typ.Method(0).Name != "WithWorkspaceTx" {
		t.Fatalf("constructor requires capabilities beyond workspace authorization: %v", typ)
	}
}
