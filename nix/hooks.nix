{ pkgs }:
{
  golangci-lint = {
    enable = true;
  };

  gotest = {
    enable = true;
    excludes = [ "^tests/e2e/" ];
  };

  golines = {
    enable = true;
    settings = {
      flags = "-m 120";
    };
  };

  generate = {
    enable = true;
    name = "Generate code such as tailwindcss, templ components and sqlc";
    entry = "task generate";
    pass_filenames = false;
  };
}