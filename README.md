![Laravel Go Quebec Incidents](banners/laravel-go-quebec-incidents.png)

# Laravel Go Quebec Incidents

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-quebec-incidents?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-quebec-incidents/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-quebec-incidents/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-quebec-incidents/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-quebec-incidents?style=flat-square)](LICENSE.md)

Quebec Law 25 confidentiality incidents (ss. 3.5 to 3.8, Regulation respecting confidentiality incidents) for [Laravel for Go](https://go.laravel.com): enter every incident in the register, assess the risk of serious injury, notify the Commission d'accès à l'information (CAI) and the persons concerned, or give a public notice, or defer the persons' notice during an investigation, list what is past your own notice target (`quebec:incidents-overdue`) and keep each entry for 5 years.

Go port of [jeffersongoncalves/laravel-quebec-incidents](https://github.com/jeffersongoncalves/laravel-quebec-incidents).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.
>
> This module gives you tooling. It does not make you compliant on its own.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-quebec-incidents
```

```go
import "github.com/jeffersongoncalves/laravel-go-quebec-incidents"

laravel.Options{
	Packages: []laravel.Package{quebecincidents.New()}, // quebec_incidents migration + quebec:incidents-overdue
}
```

| Env | Default | |
|---|---|---|
| `QUEBEC_INCIDENTS_NOTICE_TARGET_HOURS` | `72` | The act asks to notify "promptly" (s. 3.5) and sets no hours: this is your own target. `0` disables it |
| `QUEBEC_INCIDENTS_KEEP_YEARS` | `5` | How long each register entry is kept (s. 11 of the regulation) |

## Usage

```go
inc := quebecincidents.From(r)

leak, err := inc.Open(r, "Leaked backup", nil, quebecincidents.Details{  // discovered now
	DataCategories: []string{"email", "health"},
})
inc.Assess(r, &leak, quebecincidents.Serious, quebecincidents.Assessment{  // s. 3.7
	Sensitivity:  "Health information",
	Consequences: "Identity theft",
	Likelihood:   "High",
})
inc.NotifyCai(r, &leak, "CAI-123", nil)                  // s. 3.5
inc.NotifyPersons(r, &leak, nil)
// or: inc.NotifyPublicly(r, &leak, "No contact details", nil)
// or: inc.DeferPersonsNotice(r, &leak, "Police investigation")
inc.Close(r, &leak, "Rotated credentials")               // risk must be assessed

leak.OwesCaiNotice(); leak.OwesPersonsNotice(); leak.IsOverdue()
quebecincidents.Pending(r)  // still owing a CAI or persons notice
quebecincidents.Overdue(r)  // not assessed, or the CAI not notified, by your target
quebecincidents.Expired(r)  // past keep_until: you may delete them
```

`quebecincidents.NotSerious` goes in the register and owes no notice.

```bash
your-app quebec:incidents-overdue
```

Every function returns an `error`: notices for an incident not assessed as `Serious`, closing an incident before assessing it, and query errors. Differences from the PHP package: no events (call `Overdue` or `Pending` from your own schedule), and the notice target is in hours.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
