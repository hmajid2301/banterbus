{
  pkgs ? (
    let
      inherit (builtins) fetchTree fromJSON readFile;
      inherit ((fromJSON (readFile ./flake.lock)).nodes) nixpkgs gomod2nix;
    in
    import (fetchTree nixpkgs.locked) {
      overlays = [ (import "${fetchTree gomod2nix.locked}/overlay.nix") ];
    }
  ),
  mkGoEnv ? pkgs.mkGoEnv,
  gomod2nix ? pkgs.gomod2nix,
  git-hooks-lib,
  devShellPackages,
  ...
}:
let
  goEnv = mkGoEnv { pwd = ./.; };
  pre-commit-check = git-hooks-lib.run {
    src = ./.;
    package = pkgs.prek;
    hooks = import ./nix/hooks.nix { inherit pkgs; };
  };
in
pkgs.mkShell {
  hardeningDisable = [ "all" ];
  shellHook = ''
    export PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1
    export PLAYWRIGHT_BROWSERS_PATH="${pkgs.playwright-driver.browsers}"
    export PLAYWRIGHT_NODEJS_PATH="${pkgs.nodejs}/bin/node"
    export PLAYWRIGHT_CLI_PATH="${pkgs.playwright-driver}/cli.js"
    export GOOSE_MIGRATION_DIR="./internal/store/db/sqlc/migrations"
    export BANTERBUS_LOG_LEVEL=debug
    export BANTERBUS_WEBSERVER_PORT=8381
    export BANTERBUS_DB_HOST=localhost
    export BANTERBUS_DB_USERNAME=postgres
    export BANTERBUS_DB_PASSWORD=postgres
    export BANTERBUS_DB_PORT="''${POSTGRES_PORT:-15432}"
    export BANTERBUS_DB_NAME=banterbus
    # Must match docker-compose.yml, which publishes redis on REDIS_PORT (16379).
    export BANTERBUS_REDIS_ADDRESS="localhost:''${REDIS_PORT:-16379}"
    export BANTERBUS_ENVIRONMENT=local
    export BANTERBUS_AUTO_RECONNECT=true
    export BANTERBUS_JWKS_URL="http://localhost:''${OAUTH2_PORT:-19091}/default/jwks"
    # Dev OIDC via mock-oauth2-server (started by `task dev`, test profile).
    # Log in with username `admin` for full admin rights, anything else is a viewer.
    export BANTERBUS_OIDC_ISSUER_URL="http://localhost:''${OAUTH2_PORT:-19091}/default"
    export BANTERBUS_OIDC_CLIENT_ID=default
    export BANTERBUS_OIDC_CLIENT_SECRET=secret
    export BANTERBUS_OIDC_SCOPES="openid email profile offline_access questions:read questions:write groups:read groups:write"
    export BANTERBUS_ROLE_MAP='{"viewer":["questions:read","groups:read"]}'
    export CGO_ENABLED=0
    export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:14318
    export GO_NO_VENDOR_CHECKS=1

    ${pre-commit-check.shellHook}
  '';

  buildInputs = pre-commit-check.enabledPackages;
  packages = devShellPackages ++ [
    goEnv
    gomod2nix
    pkgs.gitlab-ci-local
  ];
}
