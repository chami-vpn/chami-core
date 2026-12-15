package shadowsocks_test

import (
	"testing"

	"github.com/xtls/xray-core/common/protocol"
	ss "github.com/xtls/xray-core/proxy/shadowsocks"
)

func TestSharedAccountValidators(t *testing.T) {
	user := &protocol.MemoryUser{
		Email:   "test@example.invalid",
		Account: toAccount(&ss.Account{CipherType: ss.CipherType_AES_128_GCM, Password: "test-only"}),
	}
	account := user.Account.(*ss.MemoryAccount)
	var first, second ss.Validator
	done := make(chan error, 1)
	go func() { done <- first.Add(user) }()
	err := second.Add(user)
	if other := <-done; other != nil {
		t.Fatal(other)
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx := account.Ctx
	if ctx == nil || ctx.Err() != nil {
		t.Fatal("missing active context")
	}
	if err := first.Del(user.Email); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("account cancellation did not reach the shared context")
	}
}
