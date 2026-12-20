package provider

import (
	"context"
	"testing"
)

func TestLimitedBufferNoError(t *testing.T) {
	b := limitedBuffer{limit: 4}
	if n, err := b.Write([]byte("123456")); err != nil || n != 6 || b.String() != "1234" || !b.over {
		t.Fatalf("recortar sin error: n=%d err=%v %q over=%v", n, err, b.String(), b.over)
	}
	if got := truncate("añoñoño", 2); got != "a…" {
		t.Fatalf("truncate partió un carácter: %q", got)
	}
}

func TestExecNoisyStderrOK(t *testing.T) {
	// Un comando bueno con mucho stderr (más de 1 MiB) no debe fallar.
	if _, err := Exec(context.Background(), "", "", "sh", "-c", "head -c 2000000 /dev/zero >&2; echo ok"); err != nil {
		t.Fatalf("stderr ruidoso: %v", err)
	}
}
