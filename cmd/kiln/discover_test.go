package main

import (
	"strings"
	"testing"
)

func TestDiscovery(t *testing.T) {
	t.Chdir(t.TempDir())
	write("go.mod", "module sample\n")
	write("app/services/orders_service.go", "package services;type Orders struct{}")
	write("app/controllers/orders/by_id/cancel_controller.go", "package cancel;type CancelController struct{Orders *services.Orders};func(c *CancelController)Post(){}")
	s := wiring("sync")
	if !strings.Contains(s, "/orders/{id}/cancel") || !strings.Contains(s, "Orders: vservicesOrders") {
		t.Fatal(s)
	}
	write("app/services/orders_service.go", "package services;type Orders struct{Cycle *Orders}")
	defer func() {
		if recover() == nil {
			t.Fatal("cycle accepted")
		}
	}()
	wiring("sync")
}
