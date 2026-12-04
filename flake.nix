{
  description = "In-home Nix binary cache with LAN auto-discovery";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    bundlers = {
      url = "github:NixOS/bundlers";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      bundlers,
    }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];

      forEachSystem = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      binaryInfo =
        if builtins.pathExists ./binary-url.json then
          builtins.fromJSON (builtins.readFile ./binary-url.json)
        else
          null;

      mkBinary =
        {
          system,
          tag ? (
            if binaryInfo == null then
              throw "nix-cache-discovery: binary-url.json is missing"
            else
              binaryInfo.latest
          ),
          package ? "nix-cache-discovery",
        }:
        let
          release =
            if binaryInfo == null then
              throw "nix-cache-discovery: binary-url.json is missing"
            else
              binaryInfo.releases.${tag}
                or (throw "nix-cache-discovery: release '${tag}' is not recorded in binary-url.json");
          packageInfo =
            release.packages.${package}
              or (throw "nix-cache-discovery: package '${package}' is not recorded in release '${tag}'");
          pkgs = import nixpkgs { inherit system; };
        in
        pkgs.callPackage ./nix/binary.nix {
          name = package;
          program = packageInfo.program or package;
          inherit (packageInfo) file;
          info = {
            inherit (binaryInfo) repo system;
            inherit (release) tag version;
            inherit (packageInfo) url hash;
          };
        };
    in
    {
      packages = forEachSystem (
        pkgs:
        rec {
          default = pkgs.callPackage ./nix/package.nix { };
          nix-cache-discovery = default;
        }
        //
          nixpkgs.lib.optionalAttrs
            (binaryInfo != null && binaryInfo.system == pkgs.stdenv.hostPlatform.system)
            {
              nix-cache-discovery-binary = mkBinary { system = pkgs.stdenv.hostPlatform.system; };
            }
      );

      apps = forEachSystem (pkgs: {
        ci = {
          type = "app";
          program = "${
            pkgs.writeShellApplication {
              name = "ci";
              runtimeInputs = [ pkgs.nix ];
              text = ''
                exec nix flake check "$@"
              '';
            }
          }/bin/ci";
        };
      });

      devShells = forEachSystem (pkgs: {
        default = pkgs.callPackage ./nix/devshell.nix { };
      });

      lib.mkBinary = mkBinary;
      nixosModules.default = import ./nix/module.nix;
      nixosModules.nix-cache-discovery = self.nixosModules.default;

      checks = forEachSystem (
        pkgs:
        {
          package = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
          vm = import ./tests/two-node.nix { inherit pkgs; };
          default = pkgs.runCommand "check-default" { } ''
            echo ${self.checks.${pkgs.stdenv.hostPlatform.system}.package} >/dev/null
            echo ${self.checks.${pkgs.stdenv.hostPlatform.system}.vm} >/dev/null
            touch $out
          '';

          hydra-jobs =
            assert nixpkgs.lib.assertMsg (
              builtins.attrNames self.hydraJobs == [ "x86_64-linux" ]
            ) "hydraJobs must expose only x86_64-linux";
            assert nixpkgs.lib.assertMsg (
              self.hydraJobs.x86_64-linux ? full
            ) "hydraJobs.x86_64-linux must include a full build";
            pkgs.runCommand "check-hydra-jobs" { } "touch $out";
        }
        // (import ./tests/light-nix.nix {
          inherit self pkgs;
          system = pkgs.stdenv.hostPlatform.system;
          lib = nixpkgs.lib;
        })
        // nixpkgs.lib.optionalAttrs (pkgs.stdenv.hostPlatform.system == "x86_64-linux") (
          import ./tests/heavy-nix.nix {
            inherit self pkgs bundlers;
            lib = nixpkgs.lib;
          }
        )
      );

      hydraJobs =
        let
          pkgs = nixpkgs.legacyPackages.x86_64-linux;
          lib = nixpkgs.lib;
          hydraPackages = lib.filterAttrs (_: lib.isDerivation) self.packages.x86_64-linux;
          hydraToplevels =
            lib.mapAttrs'
              (name: configuration: lib.nameValuePair "system-${name}" configuration.config.system.build.toplevel)
              (
                lib.filterAttrs (
                  _: configuration:
                  (configuration.pkgs.stdenv.hostPlatform.system or null) == "x86_64-linux"
                  && configuration.config.system.build ? toplevel
                ) (self.nixosConfigurations or { })
              );
        in
        {
          x86_64-linux =
            hydraPackages
            // hydraToplevels
            // {
              full = pkgs.linkFarm "nix-cache-discovery-full" (
                lib.mapAttrsToList (name: path: { inherit name path; }) (hydraPackages // hydraToplevels)
              );
              checks = self.checks.x86_64-linux;
            };
        };
    };
}
