{
  description = "nix-cache-discovery checks CI target";

  inputs.target.url = "path:../..";
  inputs.nixpkgs.follows = "target/nixpkgs";

  outputs =
    { self, target, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];

      mkFull =
        system:
        let
          pkgs = import nixpkgs { inherit system; };
          lib = nixpkgs.lib;
          goInventory = pkgs.runCommand "check-go-inventory-${system}" {
            nativeBuildInputs = [ pkgs.go ];
          } ''
            cp -r ${target.outPath}/. source
            chmod -R u+w source
            cd source
            export HOME=$TMPDIR
            export GOCACHE=$TMPDIR/go-cache
            export CGO_ENABLED=0
            go test ./tests/...
            touch $out
          '';
          checks =
            lib.filterAttrs (name: _: name != "vm" && name != "default") target.checks.${system}
            // import ../../tests/light-nix.nix {
              self = target;
              inherit pkgs lib system;
            }
            // {
              go-inventory = goInventory;
            };
        in
        pkgs.linkFarm "nix-cache-discovery-checks-full-${system}" (
          lib.mapAttrsToList (name: check: { inherit name; path = check; }) checks
        );
    in
    {
      hydraJobs = builtins.listToAttrs (
        map (system: {
          name = system;
          value = { full = mkFull system; };
        }) systems
      );
    };
}
