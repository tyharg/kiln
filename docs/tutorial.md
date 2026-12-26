# Your first controller and service

Start with the README's Product scaffold. Ent model files live in `ent/schema`. Regenerate them with `kiln db generate` after editing a schema. The generator accepts string, integer, bool and decimal fields. Decimal currently uses float64, so represent money as integer cents. Plurals append an s. Use simple names such as Product.

## Try a protected write

The default admin policy denies anonymous requests. For a temporary local demonstration, create `app/services/demo.go` with this seed function and run `kiln db seed` from a private terminal. Remove this helper before sharing the application.

```go
package services

import (
    "context"
    "errors"
    "fmt"
    "os"
    "time"
    "github.com/tyharg/kiln"
)

func Seed(ctx context.Context, a *kiln.App) error {
    if os.Getenv("KILN_ENV") == "production" { return errors.New("local only") }
    token, err := a.Token(ctx, kiln.Identity{ID:"demo",Role:"admin"}, 10*time.Minute)
    if err == nil { fmt.Println(token) }
    return err
}
```

Send that short-lived value as an Authorization bearer header. Keep it out of source control.

```sh
read -rs TOKEN
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Pitcher","price":98}' http://localhost:8080/api/v1/products
unset TOKEN
```

Reload /products. For browser login, verify credentials in a service and call `ctx.Login(identity)` from a POST action. See the [storefront session controller](https://github.com/tyharg/kiln-storefront/blob/main/app/controllers/session_controller.go).

## Add a service

Run `kiln g service Inventory`. In `app/services/inventory_service.go`, use your module name in place of myapp.

```go
package services

import (
    "context"
    "myapp/ent"
)

type Inventory struct { DB *ent.Client }
func (s *Inventory) Count(ctx context.Context) (int,error) {
    return s.DB.Product.Query().Count(ctx)
}
```

Add `app/controllers/inventory_controller.go`.

```go
package controllers
import (
    "myapp/app/services"
    "github.com/tyharg/kiln"
)
type InventoryController struct { Stock *services.Inventory }
// Policy: user
func (c *InventoryController) Index(ctx *kiln.Context, _ kiln.Empty) (int,error) {
    return c.Stock.Count(ctx)
}
```

Run `kiln fmt`, then `kiln routes`. The action is GET /api/v1/inventory. A signed-in server-rendered page can call it with `const count = await (await serverApi()).inventoryIndex()` after importing serverApi from @/generated/server. Use the api export of @/generated/api for browser requests.

## Request binding

Actions take a *kiln.Context and one plain input struct, and return a serializable result and error. Use kiln.Empty without input. Use string fields tagged `query:"q"` for GET filters, `ctx.Request.PathValue("id")` for identifiers, and JSON tags for request bodies. Unknown JSON fields and bodies over 1 MiB are rejected. Validation supports required, min and max for strings, integers and slices. Add Validate() error for business-specific checks. Use kiln.Fail for safe public errors.

## Partial updates

Generated PATCH inputs use kiln.Field[T] so an omitted property stays unchanged. Call Get() to distinguish an explicit zero from an absent property. A generated update with no changed fields returns 422. Null is rejected for these non-null scalar inputs.

```go
type PricePatch struct {
    Cents kiln.Field[int] `json:"cents" validate:"min=0"`
}

// In the update service, q is the Ent update builder.
if cents, present := in.Cents.Get(); present {
    q.SetCents(cents)
}
```
