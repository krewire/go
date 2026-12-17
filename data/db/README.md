# hub/db

One-stop convenience package that registers SQLite, PostgreSQL, and MySQL drivers and exposes `db.Open(databaseURL)` over `krewire/orm`.

```go
import "github.com/krewire/hub/db"

conn, err := db.Open(os.Getenv("DATABASE_URL"))
users, err := orm.For[User](conn).Get()
```
