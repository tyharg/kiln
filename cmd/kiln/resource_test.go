package main

import "testing"

func TestResourcePreflight(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Chdir(t.TempDir())
		write("go.mod", "module library\n")
		fields := []string{"name:string", "name:bool"}
		if conflict {
			write("web/app/books/page.tsx", "keep")
			fields = fields[:1]
		}
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("expected generation to fail")
				}
			}()
			generate("resource", "Book", fields, false)
		}()
		if exists("ent/schema/book.go") || exists("app/controllers/books_controller.go") {
			t.Fatal("generator wrote partial resource")
		}
		if conflict && string(read("web/app/books/page.tsx")) != "keep" {
			t.Fatal("page overwritten")
		}
	}
}
