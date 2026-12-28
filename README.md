# Actuarigo

Actuarigo projects the cash flows of in-force life insurance and annuity contracts month by month, with the assets that back them and the reinsurance that covers them. From those projections it calculates reserves, cash values and financial statements, and it values the liabilities on the US statutory, Bermuda EBS and IFRS 17 bases. It runs as a desktop app on Windows and Mac, and from the command line.

These calculations have not been vetted. Do not rely on them for valuation reporting.

The changes in each release are in [CHANGELOG.md](CHANGELOG.md).

## Download and open

Each release has a zip file for Windows and one for the Mac, on the [releases page](https://github.com/actuarigo/actuarigo/releases). The unzipped folder holds the app and a starter model: two legal entities, one valued on US statutory reserves and one on EBS and IFRS 17, with eight blocks of business and their asset holdings, all made up. The app starts at **Open a model**. **Open the starter** opens the supplied model.

The [quick start](docs/actuarial/quick_start.md) goes from the first open, including what Windows and the Mac say about an unsigned program, through a projection and the three valuations to a model of one's own.

## Documents

- [Quick start](docs/actuarial/quick_start.md)
- [The documents index](docs/actuarial/README.md): an overview of each of the ten products, the EBS and US statutory bases, the asset classes
- [IFRS 17](docs/actuarial/ifrs17.md): the IFRS 17 valuation, with the starter's two closes
- [Limitations](docs/actuarial/limitations.md): what the model does not do
- [Validation](docs/actuarial/validation.md): what is checked independently of the engine, and what is not

The same documents, except the validation page, are in the app's Help menu.

## Feedback

Bug reports, questions and requests are welcome as issues. [CONTRIBUTING.md](CONTRIBUTING.md) says what a bug report holds. Pull requests are not being taken during the beta. A security problem is reported privately, as [SECURITY.md](SECURITY.md) describes.

## License

Actuarigo is licensed under the Apache License, Version 2.0: [LICENSE](LICENSE) and [NOTICE](NOTICE). The modules and fonts it uses, and their licenses, are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## Building from source

Building needs Go 1.26 or later. From the repository's root:

```sh
go build ./...
go test -timeout 30m ./...
```

The app, served to the default browser, opened on the starter model:

```sh
go run ./cmd/actuarigo-gui -run examples/starter/model/config/projections/all_blocks.yaml
```

The app in its own window is built with the `desktop` tag. On a Mac with Apple's command-line tools (`xcode-select --install`), this builds the program itself, not the `Actuarigo.app` bundle the package holds:

```sh
go build -tags desktop ./cmd/actuarigo-gui
```

For Windows, on any machine:

```sh
GOOS=windows GOARCH=amd64 go build -tags desktop -ldflags "-H=windowsgui" -o actuarigo.exe ./cmd/actuarigo-gui
```

The starter model's projection from the command line, written to the model's `output` folder:

```sh
cd examples/starter/model
go run ../../../cmd/actuarigo -run config/projections/all_blocks.yaml
```

`go run ./cmd/actuarigo -h` lists the command line's options. The release packages, the app with the starter model beside it, are built by `tools/package_beta.sh` (`tools/package_beta.sh windows 0.3.1`). The Mac package is built on a Mac.

Last reviewed: 2026-12-25, 0.3.1.
