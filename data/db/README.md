# `pkg.krewire.com/go/data/db`

Convenience package that registers SQLite, PostgreSQL, and MySQL drivers and exposes `db.Open(databaseURL)` over `pkg.krewire.com/go/data`.

```go
import (
	"pkg.krewire.com/go/data"
	"pkg.krewire.com/go/data/db"
)

conn, err := db.Open(os.Getenv("DATABASE_URL"))
users, err := data.For[User](conn).Get()
```

Driver subpackages live under `data/db/`: `sqlite`, `postgres`, `mysql`, `mongodb`, `elasticsearch`, `redis`, and `search`.
