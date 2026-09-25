{
  description = "Development environment for BanterBus";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
    git-hooks.url = "github:cachix/git-hooks.nix";
    playwright.url = "github:pietdevries94/playwright-web-flake/1.62.1";

    gomod2nix = {
      url = "github:nix-community/gomod2nix";
      inputs.nixpkgs.follows = "nixpkgs";
      inputs.flake-utils.follows = "flake-utils";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      flake-utils,
      gomod2nix,
      git-hooks,
      playwright,
      ...
    }:
    (flake-utils.lib.eachDefaultSystem (
      system:
      let
        overlay = final: prev: {
          inherit (playwright.packages.${system})
            playwright-test
            playwright-driver
            ;
        };
        pkgs = import nixpkgs {
          inherit system;
          overlays = [ overlay ];
        };

        myPackages = with pkgs; [
          go_1_26

          goose
          air
          golangci-lint
          gotools
          gotestsum
          gocover-cobertura
          go-task
          go-mockery
          go-enum
          golines

          playwright-driver
          tailwindcss
          templ
          sqlc
          concurrently
          prettier
          sqlfluff
          rustywind
        ];

        devShellPackages =
          with pkgs;
          myPackages
          ++ [
            gitlab-ci-local
            gum
            attic-client
          ];
      in
      rec {
        packages.default = pkgs.callPackage ./. {
          inherit (gomod2nix.legacyPackages.${system}) buildGoApplication;
        };
        devShells.default = pkgs.callPackage ./shell.nix {
          inherit (gomod2nix.legacyPackages.${system}) mkGoEnv gomod2nix;
          git-hooks-lib = git-hooks.lib.${system};
          inherit devShellPackages;
        };
        packages.container = pkgs.callPackage ./containers/service.nix {
          package = packages.default;
        };
        packages.container-ci = pkgs.callPackage ./containers/ci.nix {
          inherit (gomod2nix.legacyPackages.${system}) mkGoEnv gomod2nix;
          inherit myPackages;
        };
      }
    ));
}
