package business

import (
	"strings"
	"testing"
)

func TestFormatRupiah(t *testing.T) {
	if got := FormatRupiah(85000); got != "Rp 85.000" {
		t.Fatalf("got %q, want Rp 85.000", got)
	}
	if got := FormatRupiah(1250000); got != "Rp 1.250.000" {
		t.Fatalf("got %q, want Rp 1.250.000", got)
	}
}

func TestParseOrderCommand(t *testing.T) {
	sku, qty, ok := ParseOrderCommand("order kopi-01 3")
	if !ok || sku != "KOPI-01" || qty != 3 {
		t.Fatalf("unexpected parse result: sku=%q qty=%d ok=%v", sku, qty, ok)
	}
	sku, qty, ok = ParseOrderCommand("pesan KP02")
	if !ok || sku != "KP02" || qty != 1 {
		t.Fatalf("unexpected default qty parse: sku=%q qty=%d ok=%v", sku, qty, ok)
	}
	if _, _, ok := ParseOrderCommand("harga kopi"); ok {
		t.Fatalf("expected non-order text not to parse")
	}
}

func TestFormatCatalogText(t *testing.T) {
	txt := FormatCatalogText("Kopi Senja", []Product{
		{SKU: "KP01", Name: "Kopi Susu", Price: 25000, Stock: 10, Active: true},
	})
	if !strings.Contains(txt, "Kopi Senja") || !strings.Contains(txt, "[KP01]") || !strings.Contains(txt, "Rp 25.000") {
		t.Fatalf("unexpected catalog text: %s", txt)
	}
}
