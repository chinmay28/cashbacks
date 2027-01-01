# cashbacks

A self-hosted tool that tracks card-linked offers, recurring credits and stacking deals across many credit cards, and says what to use before it expires.

**Status: design.** The requirements and the design are written, and the phase 1 contracts are in code. Nothing runs yet.

- [Requirements](docs/requirements.md)
- [Design](docs/design.md)

## Layout

| Path | What it holds |
| --- | --- |
| `docs/` | Requirements and design |
| `internal/date`, `internal/money` | Calendar dates; cents and basis points |
| `internal/card`, `internal/merchant` | Issuers, cards and merchant identity |
| `internal/offer` | Offers, captures, status rules and the add-planning contracts |
| `internal/queue` | The ranked queue every surface reads |
| `internal/notify` | Alert policy and push transport contracts |
| `migrations/` | SQLite schema |

## Develop

```sh
go vet ./...
go test ./...
```

Go 1.22 or later. There are no dependencies beyond the standard library yet.

## Ground rules

- No bank passwords, full card numbers or cookies, anywhere.
- No personal data in this repository. The database, the config and anything captured from an issuer page stay on the machine that runs the server.
- Adding an offer is the only action the system takes on a card account, and it is off until switched on per issuer.
