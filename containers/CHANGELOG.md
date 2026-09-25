# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.17] 2026-09-21

### Fixed

- Point playwright-go at the nix driver's `cli.js` (`PLAYWRIGHT_CLI_PATH`), which the
  driver keeps at the package root, so end-to-end tests can start Playwright.

### Removed

- Tailscale, Attic and OpenTofu from CI: jobs use the public substituters only.

## [0.1.16] 2026-09-21

### Changed

- Update Go to 1.26, playwright to 1.62.1 and all nix dependencies.

## [0.1.15] 2025-10-25

### Changed

- Update all nix dependencies.

## [0.1.14] 2025-10-06

### Added

- GitLab OpenTofu MR integration with JSON plan reports for merge request widgets.

### Changed

- Enhanced OpenTofu plan task to generate JSON reports for GitLab MR widget display.

## [0.1.13] 2025-09-28

### Added

- Tailscale so tofu/terraform can connect to openbao to pull secrets.
- kubectl so that CI can interact with our kube cluster.

### Changed

- Update all nix dependencies.

## [0.1.12] 2025-09-15

### Added

- Open tofu for managing infrastructure declaratively i.e. creating postgres tables.

### Changed

- Update all nix dependencies.

## [0.1.11] 2025-08-29

### Changed

- Update all nix dependencies.

## [0.1.10] 2025-08-26

### Added

- Prettier for use with templ for formatting.

### Changed

- Update all nix dependencies.

## [0.1.9] 2025-08-23

### Added

- go-enum to generate enums from comments.

## [0.1.8] - 2025-07-13

### Changed

- Updated all nix dependencies.

## [0.1.7.1] - 2025-02-10

### Changed

- Updated all nix dependencies.

## [0.1.7] - 2025-01-07

### Changed

- Updated all nix dependencies.

## [0.1.6] - 2024-12-23

### Changed

- Updated all nix dependencies including playwright to version 1.49.1.

## [0.1.5] - 2024-12-02

### Fixed

- playwright tests running in gitlab ci, include playwright-driver and env variables needed.

## [0.1.4] - 2024-12-01

### Added

- playwright-test so we can use one generic image, see if it makes much difference to job times.

## [0.1.3] - 2024-11-11

### Changed

- Updated go deps and Nix flake.lock file.

## [0.1.2] - 2024-11-01

### Fixed

- Remove playwright-test for now and reduced image size down from 3.2GB -> 1.4GB.

## [0.1.1] - 2024-10-19

### Added

- Updated docker image with gomod2nix and goenv.

## [0.1.0] - 2024-10-05

### Added

- Initial release.
