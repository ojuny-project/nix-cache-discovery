{
  self,
  pkgs,
  lib,
  system,
  ...
}:
let
  checkName = id: "check-light-nix-" + lib.replaceStrings [ "." ] [ "-" ] id;

  mkCheck =
    id: condition:
    let
      result = builtins.tryEval (builtins.deepSeq condition condition);
      passed = result.success && result.value;
    in
    pkgs.runCommand (checkName id) { } (
      if passed then
        ''
          touch $out
        ''
      else
        ''
          echo "light-nix check ${id} failed" >&2
          exit 1
        ''
    );

  scriptCheck =
    id: extra: script:
    pkgs.runCommand (checkName id) {
      nativeBuildInputs = [
        pkgs.coreutils
        pkgs.gnugrep
        pkgs.gnused
      ]
      ++ extra;
    } script;

  rejects = thunk: !(builtins.tryEval (builtins.deepSeq thunk true)).success;

  source = ../.;
  flakeText = builtins.readFile ../flake.nix;
  binaryText = builtins.readFile ../nix/binary.nix;
  binaryInfo = builtins.fromJSON (builtins.readFile ../binary-url.json);

  defaultPackage = self.packages.${system}.default;
  binaryAvailable = self.packages.${system} ? nix-cache-discovery-binary;
  binaryPackage = self.packages.${system}.nix-cache-discovery-binary or pkgs.hello;

  devShell = self.devShells.${system}.default;
  devShellInputs = (devShell.nativeBuildInputs or [ ]) ++ (devShell.buildInputs or [ ]);
  devShellNames = map (package: package.name or "") devShellInputs;
  devShellHas = needle: lib.any (name: lib.hasInfix needle name) devShellNames;
  devShellEnv =
    name:
    let
      env = devShell.env or { };
    in
    if builtins.hasAttr name devShell then
      devShell.${name}
    else if builtins.hasAttr name env then
      env.${name}
    else
      null;

  certFile = builtins.toFile "cert.pem" "";
  keyFile = builtins.toFile "key.pem" "";
  signingKeyFile = builtins.toFile "signing.key" "cache.example-1:abc";

  mkSystem =
    modules:
    lib.nixosSystem {
      inherit system;
      modules = [
        {
          system.stateVersion = "24.11";
          fileSystems."/".device = "/dev/null";
          fileSystems."/".fsType = "ext4";
          boot.loader.grub.devices = [ "/dev/vda" ];
        }
      ]
      ++ modules;
    };

  cfg =
    extra:
    (mkSystem [
      self.nixosModules.default
      extra
    ]).config;

  enabled = {
    services.nix-cache-discovery.enable = true;
  };

  withEnable = extra: lib.recursiveUpdate enabled extra;

  enabledExec = (cfg enabled).systemd.services.nix-cache-discovery.serviceConfig.ExecStart;

  execOf = extra: (cfg extra).systemd.services.nix-cache-discovery.serviceConfig.ExecStart;
  execWith = extra: execOf (withEnable extra);

  splitArgs =
    text:
    map (arg: lib.removePrefix "'" (lib.removeSuffix "'" arg)) (
      lib.filter (arg: arg != "") (lib.splitString " " text)
    );
  argsOf = text: splitArgs text;

  indexOf =
    item: list:
    let
      length = lib.length list;
      matches = lib.filter (index: lib.elemAt list index == item) (lib.range 0 (length - 1));
    in
    if matches == [ ] then null else lib.head matches;

  indexWhere =
    predicate: list:
    let
      length = lib.length list;
      matches = lib.filter (index: predicate (lib.elemAt list index)) (lib.range 0 (length - 1));
    in
    if matches == [ ] then null else lib.head matches;

  flagValue =
    flag: list:
    let
      index = indexOf flag list;
    in
    if index == null then
      null
    else if index + 1 < lib.length list then
      lib.elemAt list (index + 1)
    else
      null;

  hasPair =
    flag: value: list:
    flagValue flag list == value;

  countOf = item: list: lib.length (lib.filter (entry: entry == item) list);

  countInfix = needle: text: lib.length (lib.splitString needle text) - 1;

  inOrder =
    items: list:
    let
      positions = map (item: indexOf item list) items;
      pairs = lib.zipLists positions (lib.tail positions);
    in
    lib.all (position: position != null) positions
    && lib.all (pair: pair.fst != null && pair.snd != null && pair.fst < pair.snd) pairs;

  fw =
    nftables: extra:
    (cfg (
      lib.recursiveUpdate {
        services.nix-cache-discovery.enable = true;
        networking.nftables.enable = nftables;
      } extra
    )).networking.firewall;

  nonEmptyLines = text: lib.filter (line: line != "") (lib.splitString "\n" text);

in
{
  # INVENTORY: flake.1.2
  flake-1-2 = mkCheck "flake.1.2" (
    defaultPackage.drvPath == self.packages.${system}.nix-cache-discovery.drvPath
  );

  # INVENTORY: flake.1.3
  flake-1-3 = mkCheck "flake.1.3" (
    self.packages.${system} ? default
    && defaultPackage.drvPath == self.packages.${system}.default.drvPath
  );

  # INVENTORY: flake.1.6
  flake-1-6 = mkCheck "flake.1.6" (defaultPackage.version == "0.1.0");

  # INVENTORY: flake.2.2
  flake-2-2 = mkCheck "flake.2.2" (!(self.packages.aarch64-linux ? nix-cache-discovery-binary));

  # INVENTORY: flake.2.6
  flake-2-6 = mkCheck "flake.2.6" (
    binaryAvailable && binaryPackage.meta.mainProgram == "nix-cache-discovery"
  );

  # INVENTORY: flake.2.7
  flake-2-7 = mkCheck "flake.2.7" (rejects (self.lib.mkBinary { system = "aarch64-linux"; }).drvPath);

  # INVENTORY: flake.2.8
  flake-2-8 = mkCheck "flake.2.8" (
    lib.hasInfix "binary: could not find the bundled application path" binaryText
    && lib.hasInfix "exit 1" binaryText
  );

  # INVENTORY: flake.3.1
  flake-3-1 = mkCheck "flake.3.1" (
    (self.lib.mkBinary { system = "x86_64-linux"; }).version
    == binaryInfo.releases.${binaryInfo.latest}.version
  );

  # INVENTORY: flake.3.2
  flake-3-2 = mkCheck "flake.3.2" (
    (self.lib.mkBinary {
      system = "x86_64-linux";
      tag = "v0.1.0-hotfix-1";
    }).version == binaryInfo.releases."v0.1.0-hotfix-1".version
  );

  # INVENTORY: flake.3.3
  flake-3-3 = mkCheck "flake.3.3" (
    rejects
      (self.lib.mkBinary {
        system = "x86_64-linux";
        tag = "v9.9.9";
      }).drvPath
  );

  # INVENTORY: flake.3.4
  flake-3-4 = mkCheck "flake.3.4" (
    rejects
      (self.lib.mkBinary {
        system = "x86_64-linux";
        package = "missing";
      }).drvPath
  );

  # INVENTORY: flake.3.5
  flake-3-5 = mkCheck "flake.3.5" (
    lib.hasInfix "nix-cache-discovery: binary-url.json is missing" flakeText
    && lib.hasInfix "builtins.pathExists ./binary-url.json" flakeText
  );

  # INVENTORY: flake.3.6
  flake-3-6 = mkCheck "flake.3.6" (
    (self.lib.mkBinary { system = "x86_64-linux"; }).version
    == binaryInfo.releases.${binaryInfo.latest}.version
  );

  # INVENTORY: flake.3.7
  flake-3-7 = mkCheck "flake.3.7" (
    let
      binary = self.lib.mkBinary { system = "x86_64-linux"; };
    in
    binary.pname == "nix-cache-discovery" && binary.meta.mainProgram == "nix-cache-discovery"
  );

  # INVENTORY: flake.3.8
  flake-3-8 = mkCheck "flake.3.8" (
    lib.hasPrefix "/nix/store/" (self.lib.mkBinary { system = "x86_64-linux"; }).drvPath
    && rejects (self.lib.mkBinary { system = "aarch64-linux"; }).drvPath
  );

  # INVENTORY: flake.4.4
  flake-4-4 = mkCheck "flake.4.4" (
    self.apps.aarch64-linux ? ci && lib.hasPrefix "/nix/store/" self.apps.aarch64-linux.ci.program
  );

  # INVENTORY: flake.4.5
  flake-4-5 = mkCheck "flake.4.5" (
    lib.hasInfix "runtimeInputs = [ pkgs.nix ]" flakeText
    && lib.hasPrefix "/nix/store/" self.apps.${system}.ci.program
  );

  # INVENTORY: flake.5.1
  flake-5-1 = mkCheck "flake.5.1" (devShellHas "go-" && devShellHas "gopls" && devShellHas "gotools");

  # INVENTORY: flake.5.2
  flake-5-2 = mkCheck "flake.5.2" (devShellEnv "CGO_ENABLED" == "1");

  # INVENTORY: flake.5.3
  flake-5-3 = mkCheck "flake.5.3" (devShellEnv "CXXFLAGS" == "-std=c++23");

  # INVENTORY: flake.5.4
  flake-5-4 = mkCheck "flake.5.4" (
    devShellHas "pkg-config" && devShellHas "nix-" && devShellHas "boost"
  );

  # INVENTORY: flake.5.7
  flake-5-7 = mkCheck "flake.5.7" (devShellHas "git" && devShellHas "curl" && devShellHas "jq");

  # INVENTORY: flake.6.2
  flake-6-2 = mkCheck "flake.6.2" (
    (mkSystem [ self.nixosModules.default ]).options.services ? nix-cache-discovery
  );

  # INVENTORY: flake.6.5
  flake-6-5 = mkCheck "flake.6.5" (
    rejects
      (mkSystem [
        self.nixosModules.default
        self.nixosModules.default
        {
          services.nix-cache-discovery.enable = true;
          services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        }
      ]).config.system.build.toplevel.drvPath
  );

  # INVENTORY: flake.7.2
  flake-7-2 = mkCheck "flake.7.2" (self.checks.${system}.package.drvPath == defaultPackage.drvPath);

  # INVENTORY: flake.7.9
  flake-7-9 = mkCheck "flake.7.9" (
    let
      hydra = self.hydraJobs.${system} or { };
    in
    builtins.attrNames self.hydraJobs == [ "x86_64-linux" ]
    &&
      builtins.attrNames hydra == [
        "checks"
        "full"
      ]
    && hydra ? full
    && lib.isDerivation hydra.full
    && lib.hasInfix "self.packages.x86_64-linux" flakeText
    && builtins.attrNames hydra.checks == builtins.attrNames self.checks.${system}
  );

  # INVENTORY: flake.8.2
  flake-8-2 = mkCheck "flake.8.2" (
    lib.all (output: self.${output} ? x86_64-linux && self.${output} ? aarch64-linux) [
      "packages"
      "apps"
      "devShells"
      "checks"
    ]
  );

  # INVENTORY: flake.8.3
  flake-8-3 = mkCheck "flake.8.3" (!(self.packages ? riscv64-linux));

  # INVENTORY: flake.8.4
  flake-8-4 = mkCheck "flake.8.4" (
    self.packages.x86_64-linux ? nix-cache-discovery-binary
    && !(self.packages.aarch64-linux ? nix-cache-discovery-binary)
  );

  # INVENTORY: flake.9.2
  flake-9-2 = mkCheck "flake.9.2" (
    lib.hasInfix "nixpkgs.lib.optionalAttrs" flakeText
    && lib.hasInfix "binaryInfo.system == pkgs.stdenv.hostPlatform.system" flakeText
    && !(self.packages.aarch64-linux ? nix-cache-discovery-binary)
  );

  # INVENTORY: flake.9.4
  flake-9-4 = mkCheck "flake.9.4" (
    lib.hasInfix "builtins.fromJSON (builtins.readFile ./binary-url.json)" flakeText
  );

  # INVENTORY: flake.9.5
  flake-9-5 = mkCheck "flake.9.5" (
    binaryInfo.system == "x86_64-linux" && !(self.packages.aarch64-linux ? nix-cache-discovery-binary)
  );

  # INVENTORY: flake.10.1
  flake-10-1 = mkCheck "flake.10.1" (
    defaultPackage.meta.description == "Nix binary cache that discovers and proxies LAN peers"
  );

  # INVENTORY: flake.10.2
  flake-10-2 = mkCheck "flake.10.2" (
    defaultPackage.meta.license == lib.licenses.gpl3Only
    && (defaultPackage.meta.license.spdxId or "GPL-3.0-only") == "GPL-3.0-only"
  );

  # INVENTORY: flake.10.3
  flake-10-3 = mkCheck "flake.10.3" (
    defaultPackage.meta.platforms == lib.platforms.linux
    && lib.all (platform: lib.hasSuffix "-linux" platform) defaultPackage.meta.platforms
  );

  # INVENTORY: flake.10.4
  flake-10-4 = mkCheck "flake.10.4" (defaultPackage.meta.mainProgram == "nix-cache-discovery");

  # INVENTORY: flake.10.7
  flake-10-7 = mkCheck "flake.10.7" (lib.hasPrefix "/nix/store/" defaultPackage.drvPath);

  # INVENTORY: module.1.1
  module-1-1 = mkCheck "module.1.1" ((cfg { }).services.nix-cache-discovery.enable == false);

  # INVENTORY: module.1.4
  module-1-4 = mkCheck "module.1.4" (
    let
      disabled = cfg { services.nix-cache-discovery.enable = false; };
    in
    !(disabled.systemd.services ? nix-cache-discovery)
    && !(disabled.users.users ? nix-cache-discovery)
    && !(disabled.users.groups ? nix-cache-discovery)
    && disabled.networking.firewall.extraInputRules == ""
  );

  # INVENTORY: module.2.1
  module-2-1 = mkCheck "module.2.1" (
    (cfg { }).services.nix-cache-discovery.package.drvPath == defaultPackage.drvPath
  );

  # INVENTORY: module.2.2
  module-2-2 = mkCheck "module.2.2" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.package = pkgs.hello;
      });
    in
    lib.head arguments == "${pkgs.hello}/bin/nix-cache-discovery"
  );

  # INVENTORY: module.2.3
  module-2-3 = mkCheck "module.2.3" (
    rejects
      (cfg {
        services.nix-cache-discovery.package = "not-a-package";
      }).services.nix-cache-discovery.package
  );

  # INVENTORY: module.2.5
  module-2-5 = mkCheck "module.2.5" (
    lib.tail (
      argsOf (execWith {
        services.nix-cache-discovery.package = pkgs.hello;
      })
    ) == lib.tail (argsOf enabledExec)
  );

  # INVENTORY: module.3.1
  module-3-1 = mkCheck "module.3.1" ((cfg { }).services.nix-cache-discovery.port == 5000);

  # INVENTORY: module.3.2
  module-3-2 = mkCheck "module.3.2" (
    hasPair "--port" "65535" (
      argsOf (execWith {
        services.nix-cache-discovery.port = 65535;
      })
    )
  );

  # INVENTORY: module.3.3
  module-3-3 = mkCheck "module.3.3" (
    rejects
      (cfg {
        services.nix-cache-discovery.port = 65536;
      }).services.nix-cache-discovery.port
  );

  # INVENTORY: module.3.4
  module-3-4 = mkCheck "module.3.4" (
    let
      evaluated = cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.port = 0;
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
      };
    in
    evaluated.services.nix-cache-discovery.port == 0
    && lib.hasPrefix "/nix/store/" evaluated.system.build.toplevel.drvPath
  );

  # INVENTORY: module.3.6
  module-3-6 = mkCheck "module.3.6" (
    let
      evaluated = cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.port = 6000;
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        networking.nftables.enable = true;
      };
    in
    lib.any (value: lib.hasInfix "6000" value) evaluated.nix.settings.substituters
    && lib.hasInfix "6000" evaluated.networking.firewall.extraInputRules
  );

  # INVENTORY: module.4.1
  module-4-1 = mkCheck "module.4.1" (
    (cfg { }).services.nix-cache-discovery.listenAddress == "0.0.0.0"
  );

  # INVENTORY: module.4.2
  module-4-2 = mkCheck "module.4.2" (
    hasPair "--host" "192.168.1.5" (
      argsOf (execWith {
        services.nix-cache-discovery.listenAddress = "192.168.1.5";
      })
    )
  );

  # INVENTORY: module.4.5
  module-4-5 = mkCheck "module.4.5" (
    lib.hasInfix "--host ''" (execWith {
      services.nix-cache-discovery.listenAddress = "";
    })
  );

  # INVENTORY: module.5.1
  module-5-1 = mkCheck "module.5.1" ((cfg { }).services.nix-cache-discovery.allowedClients == [ ]);

  # INVENTORY: module.5.3
  module-5-3 = mkCheck "module.5.3" (
    hasPair "--allowed-clients" "10.0.0.0/8,192.168.1.0/24" (
      argsOf (execWith {
        services.nix-cache-discovery.allowedClients = [
          "10.0.0.0/8"
          "192.168.1.0/24"
        ];
      })
    )
  );

  # INVENTORY: module.5.4
  module-5-4 = mkCheck "module.5.4" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.allowedClients = [ "10.0.0.0/8" ];
          services.nix-cache-discovery.discovery.auto = false;
          services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        }).extraInputRules;
    in
    lib.hasInfix "10.0.0.0/8" rules && !lib.hasInfix "192.168.1.0/24" rules
  );

  # INVENTORY: module.5.5
  module-5-5 = mkCheck "module.5.5" (
    hasPair "--allowed-clients" "10.0.0.0/8" (
      argsOf (execWith {
        services.nix-cache-discovery.allowedClients = [ "10.0.0.0/8" ];
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
      })
    )
  );

  # INVENTORY: module.6.1
  module-6-1 = mkCheck "module.6.1" ((cfg { }).services.nix-cache-discovery.priority == 30);

  # INVENTORY: module.6.2
  module-6-2 = mkCheck "module.6.2" (
    hasPair "--priority" "5" (
      argsOf (execWith {
        services.nix-cache-discovery.priority = 5;
      })
    )
  );

  # INVENTORY: module.6.3
  module-6-3 = mkCheck "module.6.3" (
    hasPair "--priority" "-5" (
      argsOf (execWith {
        services.nix-cache-discovery.priority = -5;
      })
    )
  );

  # INVENTORY: module.6.4
  module-6-4 = mkCheck "module.6.4" (
    rejects (cfg { services.nix-cache-discovery.priority = 1.5; }).services.nix-cache-discovery.priority
    &&
      rejects
        (cfg { services.nix-cache-discovery.priority = "5"; }).services.nix-cache-discovery.priority
  );

  # INVENTORY: module.7.1
  module-7-1 = mkCheck "module.7.1" (
    (cfg { }).services.nix-cache-discovery.fallbackSubstituters == [ "https://cache.nixos.org" ]
  );

  # INVENTORY: module.7.2
  module-7-2 = mkCheck "module.7.2" (
    hasPair "--fallback-substituter" "https://a,https://b" (
      argsOf (execWith {
        services.nix-cache-discovery.fallbackSubstituters = [
          "https://a"
          "https://b"
        ];
      })
    )
  );

  # INVENTORY: module.7.3
  module-7-3 = mkCheck "module.7.3" (
    !lib.elem "--fallback-substituter" (
      argsOf (execWith {
        services.nix-cache-discovery.fallbackSubstituters = [ ];
      })
    )
  );

  # INVENTORY: module.8.1
  module-8-1 = mkCheck "module.8.1" ((cfg { }).services.nix-cache-discovery.exclusive == true);

  # INVENTORY: module.8.2
  module-8-2 = mkCheck "module.8.2" (
    (cfg (withEnable { })).nix.settings.substituters == [ "http://127.0.0.1:5000" ]
  );

  # INVENTORY: module.8.3
  module-8-3 = mkCheck "module.8.3" (
    (cfg (withEnable { })).nix.settings.trusted-substituters == [ "http://127.0.0.1:5000" ]
  );

  # INVENTORY: module.8.4
  module-8-4 = mkCheck "module.8.4" (
    let
      substituters =
        (cfg (withEnable {
          services.nix-cache-discovery.exclusive = false;
          nix.settings.substituters = [ "https://cache.nixos.org" ];
        })).nix.settings.substituters;
    in
    lib.head substituters == "http://127.0.0.1:5000"
    && lib.elem "https://cache.nixos.org" (lib.tail substituters)
  );

  # INVENTORY: module.8.5
  module-8-5 = mkCheck "module.8.5" (
    let
      substituters =
        (cfg (withEnable {
          services.nix-cache-discovery.exclusive = false;
          nix.settings.trusted-substituters = [ "https://cache.nixos.org" ];
        })).nix.settings.trusted-substituters;
    in
    lib.head substituters == "http://127.0.0.1:5000"
    && lib.elem "https://cache.nixos.org" (lib.tail substituters)
  );

  # INVENTORY: module.8.6
  module-8-6 = mkCheck "module.8.6" (
    execWith { services.nix-cache-discovery.exclusive = true; }
    == execWith { services.nix-cache-discovery.exclusive = false; }
  );

  # INVENTORY: module.8.7
  module-8-7 = mkCheck "module.8.7" (
    lib.elem "nix-cache-discovery"
      (cfg (withEnable {
        services.nix-cache-discovery.exclusive = true;
      })).nix.settings.extra-allowed-users
  );

  # INVENTORY: module.9.1
  module-9-1 = mkCheck "module.9.1" ((cfg { }).services.nix-cache-discovery.trustedNetworks == [ ]);

  # INVENTORY: module.9.2
  module-9-2 = mkCheck "module.9.2" (
    hasPair "--trusted-network" "203.0.113.7" (
      argsOf (execWith {
        services.nix-cache-discovery.trustedNetworks = [ "203.0.113.7" ];
      })
    )
  );

  # INVENTORY: module.9.6
  module-9-6 = mkCheck "module.9.6" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.trustedNetworks = [ "203.0.113.7" ];
      });
    in
    lib.elem "--public-ip-url" arguments && hasPair "--trust-check-interval" "60s" arguments
  );

  # INVENTORY: module.9.7
  module-9-7 = mkCheck "module.9.7" (
    hasPair "--trusted-network" "203.0.113.7,198.51.100.0/24" (
      argsOf (execWith {
        services.nix-cache-discovery.trustedNetworks = [
          "203.0.113.7"
          "198.51.100.0/24"
        ];
      })
    )
  );

  # INVENTORY: module.10.1
  module-10-1 = mkCheck "module.10.1" (
    (cfg { }).services.nix-cache-discovery.publicIpUrl == "https://api.ipify.org"
  );

  # INVENTORY: module.10.2
  module-10-2 = mkCheck "module.10.2" (
    hasPair "--public-ip-url" "https://example.org/ip" (
      argsOf (execWith {
        services.nix-cache-discovery.publicIpUrl = "https://example.org/ip";
      })
    )
  );

  # INVENTORY: module.10.3
  module-10-3 = mkCheck "module.10.3" (
    let
      evaluated = cfg { services.nix-cache-discovery.publicIpUrl = ""; };
    in
    evaluated.services.nix-cache-discovery.publicIpUrl == ""
    && lib.hasPrefix "/nix/store/" evaluated.system.build.toplevel.drvPath
  );

  # INVENTORY: module.11.1
  module-11-1 = mkCheck "module.11.1" (hasPair "--trust-check-interval" "60s" (argsOf enabledExec));

  # INVENTORY: module.11.2
  module-11-2 = mkCheck "module.11.2" (
    hasPair "--trust-check-interval" "5s" (
      argsOf (execWith {
        services.nix-cache-discovery.trustCheckInterval = 5;
      })
    )
  );

  # INVENTORY: module.11.3
  module-11-3 = mkCheck "module.11.3" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.trustCheckInterval = 0;
      }).services.nix-cache-discovery.trustCheckInterval
  );

  # INVENTORY: module.11.4
  module-11-4 = mkCheck "module.11.4" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.trustCheckInterval = -1;
      }).services.nix-cache-discovery.trustCheckInterval
  );

  # INVENTORY: module.11.5
  module-11-5 = mkCheck "module.11.5" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.trustCheckInterval = 1.5;
      }).services.nix-cache-discovery.trustCheckInterval
  );

  # INVENTORY: module.12.1
  module-12-1 = mkCheck "module.12.1" (
    (cfg { }).services.nix-cache-discovery.discovery.ranges == [ ]
  );

  # INVENTORY: module.12.2
  module-12-2 = mkCheck "module.12.2" (
    hasPair "--discovery-range" "192.168.1.0/24,10.0.0.0/8" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.ranges = [
          "192.168.1.0/24"
          "10.0.0.0/8"
        ];
      })
    )
  );

  # INVENTORY: module.13.1
  module-13-1 = mkCheck "module.13.1" (
    (cfg (withEnable { })).services.nix-cache-discovery.discovery.auto == false
    && !lib.elem "--discovery-auto" (argsOf enabledExec)
  );

  # INVENTORY: module.13.2
  module-13-2 = mkCheck "module.13.2" (
    lib.elem "--discovery-auto" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.auto = true;
      })
    )
  );

  # INVENTORY: module.13.3
  module-13-3 = mkCheck "module.13.3" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ ];
        services.nix-cache-discovery.discovery.auto = true;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.14.1
  module-14-1 = mkCheck "module.14.1" (hasPair "--discovery-interval" "60s" (argsOf enabledExec));

  # INVENTORY: module.14.2
  module-14-2 = mkCheck "module.14.2" (
    hasPair "--discovery-interval" "5s" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.interval = 5;
      })
    )
  );

  # INVENTORY: module.14.3
  module-14-3 = mkCheck "module.14.3" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.discovery.interval = 0;
      }).services.nix-cache-discovery.discovery.interval
  );

  # INVENTORY: module.14.5
  module-14-5 = mkCheck "module.14.5" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.discovery.interval = 1.5;
      }).services.nix-cache-discovery.discovery.interval
  );

  # INVENTORY: module.15.1
  module-15-1 = mkCheck "module.15.1" (hasPair "--discovery-timeout" "1500ms" (argsOf enabledExec));

  # INVENTORY: module.15.2
  module-15-2 = mkCheck "module.15.2" (
    hasPair "--discovery-timeout" "300ms" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.timeout = 300;
      })
    )
  );

  # INVENTORY: module.15.3
  module-15-3 = mkCheck "module.15.3" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.discovery.timeout = 0;
      }).services.nix-cache-discovery.discovery.timeout
  );

  # INVENTORY: module.15.5
  module-15-5 = mkCheck "module.15.5" (
    let
      value = flagValue "--discovery-timeout" (
        argsOf (execWith {
          services.nix-cache-discovery.discovery.timeout = 300;
        })
      );
    in
    value != null && lib.hasSuffix "ms" value
  );

  # INVENTORY: module.16.1
  module-16-1 = mkCheck "module.16.1" (hasPair "--discovery-workers" "256" (argsOf enabledExec));

  # INVENTORY: module.16.2
  module-16-2 = mkCheck "module.16.2" (
    hasPair "--discovery-workers" "8" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.workers = 8;
      })
    )
  );

  # INVENTORY: module.16.3
  module-16-3 = mkCheck "module.16.3" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.discovery.workers = 0;
      }).services.nix-cache-discovery.discovery.workers
  );

  # INVENTORY: module.17.1
  module-17-1 = mkCheck "module.17.1" (hasPair "--proxy-timeout" "30s" (argsOf enabledExec));

  # INVENTORY: module.17.2
  module-17-2 = mkCheck "module.17.2" (
    hasPair "--proxy-timeout" "5s" (
      argsOf (execWith {
        services.nix-cache-discovery.proxy.timeout = 5;
      })
    )
  );

  # INVENTORY: module.17.3
  module-17-3 = mkCheck "module.17.3" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.proxy.timeout = 0;
      }).services.nix-cache-discovery.proxy.timeout
  );

  # INVENTORY: module.18.1
  module-18-1 = mkCheck "module.18.1" (hasPair "--proxy-wait" "120s" (argsOf enabledExec));

  # INVENTORY: module.18.2
  module-18-2 = mkCheck "module.18.2" (
    hasPair "--proxy-wait" "30s" (
      argsOf (execWith {
        services.nix-cache-discovery.proxy.wait = 30;
      })
    )
  );

  # INVENTORY: module.18.3
  module-18-3 = mkCheck "module.18.3" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.proxy.wait = 0;
      }).services.nix-cache-discovery.proxy.wait
  );

  # INVENTORY: module.19.1
  module-19-1 = mkCheck "module.19.1" (hasPair "--proxy-retries" "3" (argsOf enabledExec));

  # INVENTORY: module.19.2
  module-19-2 = mkCheck "module.19.2" (
    hasPair "--proxy-retries" "0" (
      argsOf (execWith {
        services.nix-cache-discovery.proxy.retries = 0;
      })
    )
  );

  # INVENTORY: module.19.3
  module-19-3 = mkCheck "module.19.3" (
    rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.proxy.retries = -1;
      }).services.nix-cache-discovery.proxy.retries
  );

  # INVENTORY: module.19.6
  module-19-6 = mkCheck "module.19.6" (
    let
      value = flagValue "--proxy-retries" (
        argsOf (execWith {
          services.nix-cache-discovery.proxy.retries = 3;
        })
      );
    in
    value != null && builtins.match "[0-9]+" value != null
  );

  # INVENTORY: module.20.1
  module-20-1 = mkCheck "module.20.1" (
    (cfg { }).services.nix-cache-discovery.tls.enable == false
    && !lib.elem "--tls-cert" (argsOf enabledExec)
    && !lib.elem "--tls-key" (argsOf enabledExec)
  );

  # INVENTORY: module.20.2
  module-20-2 = mkCheck "module.20.2" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.tls.enable = true;
        services.nix-cache-discovery.tls.certFile = certFile;
        services.nix-cache-discovery.tls.keyFile = keyFile;
      });
    in
    lib.elem "--tls-cert" arguments && lib.elem "--tls-key" arguments
  );

  # INVENTORY: module.20.3
  module-20-3 = mkCheck "module.20.3" (
    lib.any (value: lib.hasInfix "https://127.0.0.1:5000" value)
      (cfg (withEnable {
        services.nix-cache-discovery.tls.enable = true;
        services.nix-cache-discovery.tls.certFile = certFile;
        services.nix-cache-discovery.tls.keyFile = keyFile;
        services.nix-cache-discovery.port = 5000;
      })).nix.settings.substituters
  );

  # INVENTORY: module.21.1
  module-21-1 = mkCheck "module.21.1" ((cfg { }).services.nix-cache-discovery.tls.certFile == null);

  # INVENTORY: module.21.2
  module-21-2 = mkCheck "module.21.2" (
    let
      value = flagValue "--tls-cert" (
        argsOf (execWith {
          services.nix-cache-discovery.tls.enable = true;
          services.nix-cache-discovery.tls.certFile = certFile;
          services.nix-cache-discovery.tls.keyFile = keyFile;
        })
      );
    in
    value != null && lib.hasPrefix "/nix/store/" value
  );

  # INVENTORY: module.21.3
  module-21-3 = mkCheck "module.21.3" (
    !lib.elem "--tls-cert" (
      argsOf (execWith {
        services.nix-cache-discovery.tls.enable = false;
        services.nix-cache-discovery.tls.certFile = certFile;
        services.nix-cache-discovery.tls.keyFile = keyFile;
      })
    )
  );

  # INVENTORY: module.21.4
  module-21-4 = mkCheck "module.21.4" (
    !(rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.tls.certFile = ./fixtures/does-not-exist.pem;
      }).services.nix-cache-discovery.tls.certFile
    )
  );

  # INVENTORY: module.21.5
  module-21-5 = mkCheck "module.21.5" (
    let
      value = flagValue "--tls-cert" (
        argsOf (execWith {
          services.nix-cache-discovery.tls.enable = true;
          services.nix-cache-discovery.tls.certFile = certFile;
          services.nix-cache-discovery.tls.keyFile = keyFile;
        })
      );
    in
    value != null && lib.hasPrefix "/nix/store/" value
  );

  # INVENTORY: module.21.6
  module-21-6 = mkCheck "module.21.6" (
    !(rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.tls.certFile = ../nix;
      }).services.nix-cache-discovery.tls.certFile
    )
  );

  # INVENTORY: module.22.1
  module-22-1 = mkCheck "module.22.1" ((cfg { }).services.nix-cache-discovery.tls.keyFile == null);

  # INVENTORY: module.22.2
  module-22-2 = mkCheck "module.22.2" (
    let
      value = flagValue "--tls-key" (
        argsOf (execWith {
          services.nix-cache-discovery.tls.enable = true;
          services.nix-cache-discovery.tls.certFile = certFile;
          services.nix-cache-discovery.tls.keyFile = keyFile;
        })
      );
    in
    value != null && lib.hasPrefix "/nix/store/" value
  );

  # INVENTORY: module.22.3
  module-22-3 = mkCheck "module.22.3" (
    !lib.elem "--tls-key" (
      argsOf (execWith {
        services.nix-cache-discovery.tls.enable = false;
        services.nix-cache-discovery.tls.certFile = certFile;
        services.nix-cache-discovery.tls.keyFile = keyFile;
      })
    )
  );

  # INVENTORY: module.22.4
  module-22-4 = mkCheck "module.22.4" (
    !(rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.tls.keyFile = ./fixtures/does-not-exist.key;
      }).services.nix-cache-discovery.tls.keyFile
    )
  );

  # INVENTORY: module.22.5
  module-22-5 = mkCheck "module.22.5" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.tls.enable = true;
        services.nix-cache-discovery.tls.certFile = certFile;
        services.nix-cache-discovery.tls.keyFile = keyFile;
      });
      certIndex = indexOf "--tls-cert" arguments;
      keyIndex = indexOf "--tls-key" arguments;
    in
    certIndex != null && keyIndex != null && certIndex < keyIndex
  );

  # INVENTORY: module.22.6
  module-22-6 = mkCheck "module.22.6" (
    let
      value = flagValue "--tls-key" (
        argsOf (execWith {
          services.nix-cache-discovery.tls.enable = true;
          services.nix-cache-discovery.tls.certFile = certFile;
          services.nix-cache-discovery.tls.keyFile = keyFile;
        })
      );
    in
    value != null && lib.hasPrefix "/nix/store/" value
  );

  # INVENTORY: module.23.1
  module-23-1 = mkCheck "module.23.1" (
    (cfg { }).services.nix-cache-discovery.signingKeyFile == null
    && !lib.elem "--secret-key-file" (argsOf enabledExec)
  );

  # INVENTORY: module.23.2
  module-23-2 = mkCheck "module.23.2" (
    let
      value = flagValue "--secret-key-file" (
        argsOf (execWith {
          services.nix-cache-discovery.signingKeyFile = signingKeyFile;
          services.nix-cache-discovery.publicKey = "cache.example-1:abc";
        })
      );
    in
    value != null && lib.hasPrefix "/nix/store/" value
  );

  # INVENTORY: module.23.4
  module-23-4 = mkCheck "module.23.4" (
    !(rejects
      (cfg {
        services.nix-cache-discovery.enable = true;
        services.nix-cache-discovery.signingKeyFile = ./fixtures/does-not-exist.key;
      }).services.nix-cache-discovery.signingKeyFile
    )
  );

  # INVENTORY: module.23.5
  module-23-5 = mkCheck "module.23.5" (
    (cfg (withEnable {
      services.nix-cache-discovery.signingKeyFile = signingKeyFile;
      services.nix-cache-discovery.publicKey = "cache.example-1:abc";
    })).nix.settings.require-sigs == true
  );

  # INVENTORY: module.23.6
  module-23-6 = mkCheck "module.23.6" (
    let
      disabled = cfg {
        services.nix-cache-discovery.enable = false;
        services.nix-cache-discovery.signingKeyFile = signingKeyFile;
        services.nix-cache-discovery.publicKey = "cache.example-1:abc";
      };
    in
    !(disabled.systemd.services ? nix-cache-discovery)
    && disabled.nix.settings.require-sigs == (cfg { }).nix.settings.require-sigs
  );

  # INVENTORY: module.24.1
  module-24-1 = mkCheck "module.24.1" (
    let
      keys =
        (cfg (withEnable {
          services.nix-cache-discovery.publicKey = null;
        })).nix.settings.trusted-public-keys;
    in
    keys == (cfg { }).nix.settings.trusted-public-keys && !lib.elem "cache.example-1:abc" keys
  );

  # INVENTORY: module.24.2
  module-24-2 = mkCheck "module.24.2" (
    let
      keys =
        (cfg (withEnable {
          services.nix-cache-discovery.publicKey = "cache.example-1:abc";
        })).nix.settings.trusted-public-keys;
    in
    lib.elem "cache.example-1:abc" keys
    && countOf "cache.example-1:abc" keys == 1
    && lib.all (key: lib.elem key keys) (cfg { }).nix.settings.trusted-public-keys
  );

  # INVENTORY: module.24.3
  module-24-3 = mkCheck "module.24.3" (
    lib.elem "--trusted-public-key=cache.example-1:abc" (
      argsOf (execWith {
        services.nix-cache-discovery.publicKey = "cache.example-1:abc";
      })
    )
  );

  # INVENTORY: module.24.4
  module-24-4 = mkCheck "module.24.4" (
    let
      keys =
        (cfg (withEnable {
          services.nix-cache-discovery.publicKey = "cache.example-1:abc";
          nix.settings.trusted-public-keys = [ "cache.nixos.org-1:xyz" ];
        })).nix.settings.trusted-public-keys;
    in
    lib.elem "cache.nixos.org-1:xyz" keys && lib.elem "cache.example-1:abc" keys
  );

  # INVENTORY: module.24.5
  module-24-5 = mkCheck "module.24.5" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.publicKey = "not-a-key";
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.24.6
  module-24-6 = mkCheck "module.24.6" (
    (cfg (withEnable {
      services.nix-cache-discovery.publicKey = "cache.example-1:abc";
    })).nix.settings.require-sigs == false
  );

  # INVENTORY: module.25.1
  module-25-1 = mkCheck "module.25.1" (
    lib.elem "--verify-fallback-signatures=true" (argsOf enabledExec)
  );

  # INVENTORY: module.25.2
  module-25-2 = mkCheck "module.25.2" (
    lib.elem "--verify-fallback-signatures=false" (
      argsOf (execWith {
        services.nix-cache-discovery.verifyFallbackSignatures = false;
      })
    )
  );

  # INVENTORY: module.26.1
  module-26-1 = mkCheck "module.26.1" ((cfg { }).services.nix-cache-discovery.openFirewall == true);

  # INVENTORY: module.26.2
  module-26-2 = mkCheck "module.26.2" (
    let
      firewall =
        (cfg (withEnable {
          services.nix-cache-discovery.openFirewall = false;
        })).networking.firewall;
      baseline = (cfg { }).networking.firewall;
    in
    firewall.extraInputRules == ""
    && firewall.extraCommands == baseline.extraCommands
    && firewall.extraStopCommands == baseline.extraStopCommands
  );

  # INVENTORY: module.26.3
  module-26-3 = mkCheck "module.26.3" (
    let
      firewall =
        (cfg (withEnable {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
          networking.nftables.enable = true;
        })).networking.firewall;
    in
    lib.hasInfix "tcp dport 5000 accept" firewall.extraInputRules && firewall.extraCommands == ""
  );

  # INVENTORY: module.26.4
  module-26-4 = mkCheck "module.26.4" (
    let
      firewall =
        (cfg (withEnable {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
          networking.nftables.enable = false;
        })).networking.firewall;
    in
    lib.hasInfix "iptables -w -A nixos-fw" firewall.extraCommands
    && lib.hasInfix "iptables -w -D nixos-fw" firewall.extraStopCommands
  );

  # INVENTORY: module.26.5
  module-26-5 = mkCheck "module.26.5" (
    let
      ranges = {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        networking.nftables.enable = true;
      };
      open = cfg (
        withEnable (
          lib.recursiveUpdate ranges {
            services.nix-cache-discovery.openFirewall = true;
          }
        )
      );
      closed = cfg (
        withEnable (
          lib.recursiveUpdate ranges {
            services.nix-cache-discovery.openFirewall = false;
          }
        )
      );
    in
    open.systemd.services.nix-cache-discovery.serviceConfig.ExecStart
    == closed.systemd.services.nix-cache-discovery.serviceConfig.ExecStart
    && open.networking.firewall.extraInputRules != closed.networking.firewall.extraInputRules
  );

  # INVENTORY: module.26.6
  module-26-6 = mkCheck "module.26.6" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
        }).extraInputRules;
      prefixes = [
        "10.0.0.0/8"
        "172.16.0.0/12"
        "192.168.0.0/16"
        "169.254.0.0/16"
        "fc00::/7"
        "fe80::/10"
      ];
    in
    lib.all (prefix: lib.hasInfix prefix rules) prefixes
  );

  # INVENTORY: module.27.1
  module-27-1 = mkCheck "module.27.1" (
    execWith { services.nix-cache-discovery.extraArgs = [ ]; } == enabledExec
  );

  # INVENTORY: module.27.2
  module-27-2 = mkCheck "module.27.2" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.extraArgs = [
          "--log-level"
          "debug"
        ];
      });
    in
    lib.last arguments == "debug" && lib.elemAt arguments (lib.length arguments - 2) == "--log-level"
  );

  # INVENTORY: module.27.5
  module-27-5 = mkCheck "module.27.5" (
    lib.hasInfix "'https://a b'" (execWith {
      services.nix-cache-discovery.extraArgs = [
        "--fallback-substituter"
        "https://a b"
      ];
    })
  );

  # INVENTORY: module.28.1
  module-28-1 = mkCheck "module.28.1" (
    rejects
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ ];
        services.nix-cache-discovery.discovery.auto = false;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.28.3
  module-28-3 = mkCheck "module.28.3" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ ];
        services.nix-cache-discovery.discovery.auto = true;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.28.4
  module-28-4 = mkCheck "module.28.4" (
    lib.hasPrefix "/nix/store/"
      (cfg {
        services.nix-cache-discovery.enable = false;
        services.nix-cache-discovery.discovery.ranges = [ ];
      }).system.build.toplevel.drvPath
  );

  # INVENTORY: module.28.6
  module-28-6 = mkCheck "module.28.6" (
    rejects
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ ];
        services.nix-cache-discovery.discovery.auto = false;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.29.1
  module-29-1 = mkCheck "module.29.1" (
    rejects
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.signingKeyFile = signingKeyFile;
        services.nix-cache-discovery.publicKey = null;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.29.2
  module-29-2 = mkCheck "module.29.2" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.signingKeyFile = signingKeyFile;
        services.nix-cache-discovery.publicKey = "k";
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.29.3
  module-29-3 = mkCheck "module.29.3" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.signingKeyFile = null;
        services.nix-cache-discovery.publicKey = "k";
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.29.4
  module-29-4 = mkCheck "module.29.4" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.signingKeyFile = null;
        services.nix-cache-discovery.publicKey = null;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.29.5
  module-29-5 = mkCheck "module.29.5" (
    lib.hasPrefix "/nix/store/"
      (cfg {
        services.nix-cache-discovery.enable = false;
        services.nix-cache-discovery.signingKeyFile = signingKeyFile;
        services.nix-cache-discovery.publicKey = null;
      }).system.build.toplevel.drvPath
  );

  # INVENTORY: module.29.6
  module-29-6 = mkCheck "module.29.6" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.signingKeyFile = builtins.toFile "empty-file" "";
        services.nix-cache-discovery.publicKey = "cache.example-1:abc";
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.30.1
  module-30-1 = mkCheck "module.30.1" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.tls.enable = true;
        services.nix-cache-discovery.tls.certFile = certFile;
        services.nix-cache-discovery.tls.keyFile = keyFile;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.30.2
  module-30-2 = mkCheck "module.30.2" (
    rejects
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.tls.enable = true;
        services.nix-cache-discovery.tls.certFile = certFile;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.30.3
  module-30-3 = mkCheck "module.30.3" (
    rejects
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.tls.enable = true;
        services.nix-cache-discovery.tls.keyFile = keyFile;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.30.4
  module-30-4 = mkCheck "module.30.4" (
    rejects
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.tls.enable = true;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.30.5
  module-30-5 = mkCheck "module.30.5" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.tls.enable = false;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: module.30.6
  module-30-6 = mkCheck "module.30.6" (
    lib.hasPrefix "/nix/store/"
      (cfg (withEnable {
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.tls.enable = false;
        services.nix-cache-discovery.tls.certFile = certFile;
        services.nix-cache-discovery.tls.keyFile = keyFile;
      })).system.build.toplevel.drvPath
  );

  # INVENTORY: nixclient.1.1
  nixclient-1-1 = mkCheck "nixclient.1.1" (
    lib.elem "http://127.0.0.1:5000"
      (cfg (withEnable {
        services.nix-cache-discovery.tls.enable = false;
        services.nix-cache-discovery.port = 5000;
      })).nix.settings.substituters
  );

  # INVENTORY: nixclient.1.2
  nixclient-1-2 = mkCheck "nixclient.1.2" (
    lib.elem "https://127.0.0.1:5000"
      (cfg (withEnable {
        services.nix-cache-discovery.tls.enable = true;
        services.nix-cache-discovery.tls.certFile = certFile;
        services.nix-cache-discovery.tls.keyFile = keyFile;
        services.nix-cache-discovery.port = 5000;
      })).nix.settings.substituters
  );

  # INVENTORY: nixclient.1.3
  nixclient-1-3 = mkCheck "nixclient.1.3" (
    lib.elem "http://127.0.0.1:6000"
      (cfg (withEnable {
        services.nix-cache-discovery.port = 6000;
      })).nix.settings.substituters
  );

  # INVENTORY: nixclient.1.4
  nixclient-1-4 = mkCheck "nixclient.1.4" (
    lib.elem "http://127.0.0.1:5000" (cfg enabled).nix.settings.substituters
  );

  # INVENTORY: nixclient.1.5
  nixclient-1-5 = mkCheck "nixclient.1.5" (
    lib.elem "http://127.0.0.1:5000" (cfg enabled).nix.settings.trusted-substituters
  );

  # INVENTORY: nixclient.1.6
  nixclient-1-6 = mkCheck "nixclient.1.6" (
    lib.elem "nix-cache-discovery" (cfg enabled).nix.settings.extra-allowed-users
  );

  # INVENTORY: nixclient.1.7
  nixclient-1-7 = mkCheck "nixclient.1.7" (
    lib.head
      (cfg (withEnable {
        services.nix-cache-discovery.exclusive = false;
        nix.settings.substituters = [ "https://cache.nixos.org" ];
      })).nix.settings.substituters == "http://127.0.0.1:5000"
  );

  # INVENTORY: nixclient.1.8
  nixclient-1-8 = mkCheck "nixclient.1.8" (
    lib.head
      (cfg (withEnable {
        services.nix-cache-discovery.listenAddress = "192.168.1.5";
      })).nix.settings.substituters == "http://127.0.0.1:5000"
  );

  # INVENTORY: systemd.1.1
  systemd-1-1 = mkCheck "systemd.1.1" (
    (cfg enabled).systemd.services.nix-cache-discovery.description == "LAN-discovering Nix binary cache"
  );

  # INVENTORY: systemd.1.3
  systemd-1-3 = mkCheck "systemd.1.3" (
    (cfg enabled).systemd.services.nix-cache-discovery.wants == [ "network-online.target" ]
  );

  # INVENTORY: systemd.1.4
  systemd-1-4 = mkCheck "systemd.1.4" (
    (cfg enabled).systemd.services.nix-cache-discovery.after == [
      "network-online.target"
      "nix-daemon.service"
    ]
  );

  # INVENTORY: systemd.1.5
  systemd-1-5 = mkCheck "systemd.1.5" (
    (cfg enabled).systemd.services.nix-cache-discovery.wantedBy == [ "multi-user.target" ]
  );

  # INVENTORY: systemd.1.6
  systemd-1-6 = mkCheck "systemd.1.6" (
    let
      withSsh = {
        services.openssh.enable = true;
      };
    in
    (cfg (lib.recursiveUpdate enabled withSsh)).systemd.services.sshd.after == (cfg withSsh)
    .systemd.services.sshd.after
  );

  # INVENTORY: systemd.2.2
  systemd-2-2 = mkCheck "systemd.2.2" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.listenAddress = "127.0.0.1";
        services.nix-cache-discovery.port = 5055;
        services.nix-cache-discovery.priority = 7;
      });
    in
    hasPair "--host" "127.0.0.1" arguments
    && hasPair "--port" "5055" arguments
    && hasPair "--priority" "7" arguments
  );

  # INVENTORY: systemd.2.3
  systemd-2-3 = mkCheck "systemd.2.3" (hasPair "--store" "daemon" (argsOf enabledExec));

  # INVENTORY: systemd.2.4
  systemd-2-4 = mkCheck "systemd.2.4" (
    lib.hasInfix "'value with spaces'" (execWith {
      services.nix-cache-discovery.extraArgs = [ "value with spaces" ];
    })
  );

  # INVENTORY: systemd.2.5
  systemd-2-5 = mkCheck "systemd.2.5" (builtins.isString enabledExec);

  # INVENTORY: systemd.2.7
  systemd-2-7 = mkCheck "systemd.2.7" (
    let
      arguments = argsOf enabledExec;
      flags = [
        "--host"
        "--port"
        "--priority"
        "--store"
        "--allowed-clients"
        "--discovery-range"
        "--discovery-interval"
        "--discovery-timeout"
        "--discovery-workers"
        "--proxy-timeout"
        "--proxy-retries"
        "--proxy-wait"
      ];
    in
    lib.all (flag: countOf flag arguments == 1) flags
  );

  # INVENTORY: systemd.3.1
  systemd-3-1 = mkCheck "systemd.3.1" (
    hasPair "--discovery-interval" "5s" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.interval = 5;
      })
    )
  );

  # INVENTORY: systemd.3.2
  systemd-3-2 = mkCheck "systemd.3.2" (
    hasPair "--discovery-timeout" "300ms" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.timeout = 300;
      })
    )
  );

  # INVENTORY: systemd.3.3
  systemd-3-3 = mkCheck "systemd.3.3" (
    hasPair "--discovery-workers" "8" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.workers = 8;
      })
    )
  );

  # INVENTORY: systemd.3.4
  systemd-3-4 = mkCheck "systemd.3.4" (
    hasPair "--discovery-range" "192.168.1.0/24,10.0.0.0/8" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.ranges = [
          "192.168.1.0/24"
          "10.0.0.0/8"
        ];
      })
    )
  );

  # INVENTORY: systemd.3.5
  systemd-3-5 = mkCheck "systemd.3.5" (
    lib.elem "--discovery-auto" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.auto = true;
        services.nix-cache-discovery.discovery.ranges = [ ];
      })
    )
  );

  # INVENTORY: systemd.3.6
  systemd-3-6 = mkCheck "systemd.3.6" (
    !lib.elem "--discovery-auto" (
      argsOf (execWith {
        services.nix-cache-discovery.discovery.auto = false;
      })
    )
  );

  # INVENTORY: systemd.3.7
  systemd-3-7 = mkCheck "systemd.3.7" (
    lib.hasInfix "--discovery-range ''" (execWith {
      services.nix-cache-discovery.discovery.auto = true;
      services.nix-cache-discovery.discovery.ranges = [ ];
    })
  );

  # INVENTORY: systemd.4.1
  systemd-4-1 = mkCheck "systemd.4.1" (
    hasPair "--fallback-substituter" "https://a,https://b" (
      argsOf (execWith {
        services.nix-cache-discovery.fallbackSubstituters = [
          "https://a"
          "https://b"
        ];
      })
    )
  );

  # INVENTORY: systemd.4.2
  systemd-4-2 = mkCheck "systemd.4.2" (
    !lib.elem "--fallback-substituter" (
      argsOf (execWith {
        services.nix-cache-discovery.fallbackSubstituters = [ ];
      })
    )
  );

  # INVENTORY: systemd.4.3
  systemd-4-3 = mkCheck "systemd.4.3" (
    lib.elem "--trusted-public-key=cache.example-1:abc" (
      argsOf (execWith {
        services.nix-cache-discovery.publicKey = "cache.example-1:abc";
      })
    )
  );

  # INVENTORY: systemd.4.4
  systemd-4-4 = mkCheck "systemd.4.4" (
    let
      arguments = argsOf enabledExec;
    in
    lib.elem "--public-ip-url" arguments && hasPair "--trust-check-interval" "60s" arguments
  );

  # INVENTORY: systemd.4.5
  systemd-4-5 = mkCheck "systemd.4.5" (
    hasPair "--trusted-network" "203.0.113.7" (
      argsOf (execWith {
        services.nix-cache-discovery.trustedNetworks = [ "203.0.113.7" ];
      })
    )
  );

  # INVENTORY: systemd.4.6
  systemd-4-6 = mkCheck "systemd.4.6" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.tls.enable = true;
        services.nix-cache-discovery.tls.certFile = certFile;
        services.nix-cache-discovery.tls.keyFile = keyFile;
      });
    in
    lib.elem "--tls-cert" arguments && lib.elem "--tls-key" arguments
  );

  # INVENTORY: systemd.4.7
  systemd-4-7 = mkCheck "systemd.4.7" (
    lib.elem "--secret-key-file" (
      argsOf (execWith {
        services.nix-cache-discovery.signingKeyFile = signingKeyFile;
        services.nix-cache-discovery.publicKey = "cache.example-1:abc";
      })
    )
  );

  # INVENTORY: systemd.4.8
  systemd-4-8 = mkCheck "systemd.4.8" (
    inOrder
      [
        "--discovery-interval"
        "--fallback-substituter"
        "--trusted-public-key=cache.example-1:abc"
        "--verify-fallback-signatures=true"
        "--public-ip-url"
        "--trust-check-interval"
        "--trusted-network"
        "--tls-cert"
        "--tls-key"
        "--secret-key-file"
        "--log-level"
      ]
      (
        argsOf (execWith {
          services.nix-cache-discovery.fallbackSubstituters = [ "https://cache.nixos.org" ];
          services.nix-cache-discovery.publicKey = "cache.example-1:abc";
          services.nix-cache-discovery.trustedNetworks = [ "203.0.113.7" ];
          services.nix-cache-discovery.tls.enable = true;
          services.nix-cache-discovery.tls.certFile = certFile;
          services.nix-cache-discovery.tls.keyFile = keyFile;
          services.nix-cache-discovery.signingKeyFile = signingKeyFile;
          services.nix-cache-discovery.extraArgs = [
            "--log-level"
            "debug"
          ];
        })
      )
  );

  # INVENTORY: systemd.5.1
  systemd-5-1 = mkCheck "systemd.5.1" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.extraArgs = [
          "--log-level"
          "debug"
        ];
      });
    in
    lib.last arguments == "debug" && lib.elemAt arguments (lib.length arguments - 2) == "--log-level"
  );

  # INVENTORY: systemd.5.2
  systemd-5-2 = mkCheck "systemd.5.2" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.extraArgs = [
          "--priority"
          "5"
          "--log-level"
          "debug"
        ];
      });
      tail = lib.drop (lib.length arguments - 4) arguments;
    in
    tail == [
      "--priority"
      "5"
      "--log-level"
      "debug"
    ]
  );

  # INVENTORY: systemd.5.3
  systemd-5-3 = mkCheck "systemd.5.3" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.extraArgs = [
          "--port"
          "6000"
        ];
      });
    in
    lib.last arguments == "6000"
    && lib.elemAt arguments (lib.length arguments - 2) == "--port"
    && hasPair "--port" "5000" arguments
  );

  # INVENTORY: systemd.5.4
  systemd-5-4 = mkCheck "systemd.5.4" (
    lib.hasInfix "'https://a b'" (execWith {
      services.nix-cache-discovery.extraArgs = [
        "--fallback-substituter"
        "https://a b"
      ];
    })
  );

  # INVENTORY: systemd.5.5
  systemd-5-5 = mkCheck "systemd.5.5" (
    let
      arguments = argsOf (execWith {
        services.nix-cache-discovery.extraArgs = [
          "--port"
          "6001"
        ];
      });
    in
    lib.last arguments == "6001" && lib.elemAt arguments (lib.length arguments - 2) == "--port"
  );

  # INVENTORY: systemd.5.6
  systemd-5-6 = mkCheck "systemd.5.6" (
    execWith { services.nix-cache-discovery.extraArgs = [ ]; } == enabledExec
  );

  # INVENTORY: systemd.6.3
  systemd-6-3 = mkCheck "systemd.6.3" (
    let
      shell = (cfg enabled).users.users.nix-cache-discovery.shell;
    in
    shell == null || lib.hasInfix "shadow" (toString shell) || lib.hasSuffix "nologin" (toString shell)
  );

  # INVENTORY: systemd.6.4
  systemd-6-4 = mkCheck "systemd.6.4" (
    lib.elem "nix-cache-discovery" (cfg enabled).nix.settings.extra-allowed-users
  );

  # INVENTORY: systemd.6.6
  systemd-6-6 = mkCheck "systemd.6.6" (
    let
      disabled = cfg { services.nix-cache-discovery.enable = false; };
    in
    !(disabled.users.users ? nix-cache-discovery)
    && !(disabled.users.groups ? nix-cache-discovery)
    && !lib.elem "nix-cache-discovery" (disabled.nix.settings.extra-allowed-users or [ ])
  );

  # INVENTORY: systemd.6.7
  systemd-6-7 = mkCheck "systemd.6.7" (
    (cfg enabled).users.users.nix-cache-discovery.home == "/var/empty"
  );

  # INVENTORY: systemd.7.1
  systemd-7-1 = mkCheck "systemd.7.1" (
    (cfg enabled).systemd.services.nix-cache-discovery.serviceConfig.Restart == "always"
  );

  # INVENTORY: systemd.7.2
  systemd-7-2 = mkCheck "systemd.7.2" (
    (cfg enabled).systemd.services.nix-cache-discovery.serviceConfig.RestartSec == "5s"
  );

  # INVENTORY: systemd.8.1
  systemd-8-1 = mkCheck "systemd.8.1" (
    let
      config = (cfg enabled).systemd.services.nix-cache-discovery.serviceConfig;
    in
    config.NoNewPrivileges == true && config.PrivateTmp == true && config.PrivateDevices == true
  );

  # INVENTORY: systemd.8.2
  systemd-8-2 = mkCheck "systemd.8.2" (
    let
      config = (cfg enabled).systemd.services.nix-cache-discovery.serviceConfig;
    in
    config.ProtectSystem == "strict" && config.ProtectHome == true
  );

  # INVENTORY: systemd.8.3
  systemd-8-3 = mkCheck "systemd.8.3" (
    let
      config = (cfg enabled).systemd.services.nix-cache-discovery.serviceConfig;
    in
    config.ProtectKernelTunables == true
    && config.ProtectKernelModules == true
    && config.ProtectControlGroups == true
  );

  # INVENTORY: systemd.8.4
  systemd-8-4 = mkCheck "systemd.8.4" (
    (cfg enabled).systemd.services.nix-cache-discovery.serviceConfig.RestrictAddressFamilies == [
      "AF_INET"
      "AF_INET6"
      "AF_NETLINK"
      "AF_UNIX"
    ]
  );

  # INVENTORY: systemd.8.5
  systemd-8-5 = mkCheck "systemd.8.5" (
    let
      config = (cfg enabled).systemd.services.nix-cache-discovery.serviceConfig;
    in
    config.RestrictNamespaces == true && config.LockPersonality == true
  );

  # INVENTORY: firewall.1.1
  firewall-1-1 = mkCheck "firewall.1.1" (
    (fw true {
      services.nix-cache-discovery.openFirewall = true;
      services.nix-cache-discovery.port = 5000;
      services.nix-cache-discovery.allowedClients = [
        "192.168.1.0/24"
        "10.0.0.0/8"
      ];
      services.nix-cache-discovery.discovery.ranges = [
        "192.168.1.0/24"
        "10.0.0.0/8"
      ];
    }).extraInputRules == "ip saddr { 192.168.1.0/24, 10.0.0.0/8 } tcp dport 5000 accept"
  );

  # INVENTORY: firewall.1.2
  firewall-1-2 = mkCheck "firewall.1.2" (
    (fw true {
      services.nix-cache-discovery.openFirewall = true;
      services.nix-cache-discovery.allowedClients = [
        "fd00::/64"
        "fe80::/10"
      ];
      services.nix-cache-discovery.discovery.ranges = [
        "fd00::/64"
        "fe80::/10"
      ];
    }).extraInputRules == "ip6 saddr { fd00::/64, fe80::/10 } tcp dport 5000 accept"
  );

  # INVENTORY: firewall.1.3
  firewall-1-3 = mkCheck "firewall.1.3" (
    (fw true {
      services.nix-cache-discovery.openFirewall = true;
      services.nix-cache-discovery.allowedClients = [
        "192.168.1.0/24"
        "fd00::/64"
      ];
      services.nix-cache-discovery.discovery.ranges = [
        "192.168.1.0/24"
        "fd00::/64"
      ];
    }).extraInputRules
    == "ip saddr { 192.168.1.0/24 } tcp dport 5000 accept\nip6 saddr { fd00::/64 } tcp dport 5000 accept"
  );

  # INVENTORY: firewall.1.4
  firewall-1-4 = mkCheck "firewall.1.4" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.allowedClients = [ "192.168.1.0/24" ];
          services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        }).extraInputRules;
    in
    lib.hasInfix "ip saddr" rules && !lib.hasInfix "ip6 " rules
  );

  # INVENTORY: firewall.1.5
  firewall-1-5 = mkCheck "firewall.1.5" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.allowedClients = [ "fd00::/64" ];
          services.nix-cache-discovery.discovery.ranges = [ "fd00::/64" ];
        }).extraInputRules;
    in
    lib.hasInfix "ip6 saddr" rules && !lib.hasInfix "ip saddr" rules
  );

  # INVENTORY: firewall.1.6
  firewall-1-6 = mkCheck "firewall.1.6" (
    lib.hasSuffix "tcp dport 6000 accept"
      (fw true {
        services.nix-cache-discovery.openFirewall = true;
        services.nix-cache-discovery.port = 6000;
        services.nix-cache-discovery.allowedClients = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
      }).extraInputRules
  );

  # INVENTORY: firewall.1.7
  firewall-1-7 = mkCheck "firewall.1.7" (
    (fw true {
      services.nix-cache-discovery.openFirewall = true;
      services.nix-cache-discovery.allowedClients = [ ];
      services.nix-cache-discovery.discovery.ranges = [ ];
      services.nix-cache-discovery.discovery.auto = false;
    }).extraInputRules == ""
  );

  # INVENTORY: firewall.2.1
  firewall-2-1 = mkCheck "firewall.2.1" (
    lib.hasInfix "iptables -w -A nixos-fw -p tcp -s 192.168.1.0/24 --dport 5000 -j nixos-fw-accept"
      (fw false {
        services.nix-cache-discovery.openFirewall = true;
        services.nix-cache-discovery.port = 5000;
        services.nix-cache-discovery.allowedClients = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
      }).extraCommands
  );

  # INVENTORY: firewall.2.2
  firewall-2-2 = mkCheck "firewall.2.2" (
    lib.hasInfix "ip6tables -w -A nixos-fw -p tcp -s fd00::/64 --dport 5000 -j nixos-fw-accept"
      (fw false {
        services.nix-cache-discovery.openFirewall = true;
        services.nix-cache-discovery.allowedClients = [ "fd00::/64" ];
        services.nix-cache-discovery.discovery.ranges = [ "fd00::/64" ];
      }).extraCommands
  );

  # INVENTORY: firewall.2.3
  firewall-2-3 = mkCheck "firewall.2.3" (
    let
      firewall = fw false {
        services.nix-cache-discovery.openFirewall = true;
        services.nix-cache-discovery.allowedClients = [
          "192.168.1.0/24"
          "fd00::/64"
        ];
        services.nix-cache-discovery.discovery.ranges = [
          "192.168.1.0/24"
          "fd00::/64"
        ];
      };
    in
    lib.hasInfix "iptables -w -D nixos-fw" firewall.extraStopCommands
    && lib.hasInfix "ip6tables -w -D nixos-fw" firewall.extraStopCommands
  );

  # INVENTORY: firewall.2.4
  firewall-2-4 = mkCheck "firewall.2.4" (
    let
      lines =
        nonEmptyLines
          (fw false {
            services.nix-cache-discovery.openFirewall = true;
            services.nix-cache-discovery.allowedClients = [
              "192.168.1.0/24"
              "fd00::/64"
            ];
            services.nix-cache-discovery.discovery.ranges = [
              "192.168.1.0/24"
              "fd00::/64"
            ];
          }).extraStopCommands;
    in
    lib.all (line: lib.hasSuffix "|| true" line) lines
  );

  # INVENTORY: firewall.2.5
  firewall-2-5 = mkCheck "firewall.2.5" (
    lib.hasInfix "--dport 6000"
      (fw false {
        services.nix-cache-discovery.openFirewall = true;
        services.nix-cache-discovery.port = 6000;
        services.nix-cache-discovery.allowedClients = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
      }).extraCommands
  );

  # INVENTORY: firewall.2.6
  firewall-2-6 = mkCheck "firewall.2.6" (
    let
      firewall = fw false {
        services.nix-cache-discovery.openFirewall = true;
        services.nix-cache-discovery.allowedClients = [
          "192.168.1.0/24"
          "fd00::/64"
        ];
        services.nix-cache-discovery.discovery.ranges = [
          "192.168.1.0/24"
          "fd00::/64"
        ];
      };
      addLines = nonEmptyLines firewall.extraCommands;
      stopLines = nonEmptyLines firewall.extraStopCommands;
      v4Add = indexWhere (
        line: lib.hasPrefix "iptables" line && lib.hasInfix "-A nixos-fw" line
      ) addLines;
      v6Add = indexWhere (
        line: lib.hasPrefix "ip6tables" line && lib.hasInfix "-A nixos-fw" line
      ) addLines;
      v4Stop = indexWhere (
        line: lib.hasPrefix "iptables" line && lib.hasInfix "-D nixos-fw" line
      ) stopLines;
      v6Stop = indexWhere (
        line: lib.hasPrefix "ip6tables" line && lib.hasInfix "-D nixos-fw" line
      ) stopLines;
    in
    v4Add != null
    && v6Add != null
    && v4Add < v6Add
    && v4Stop != null
    && v6Stop != null
    && v4Stop < v6Stop
  );

  # INVENTORY: firewall.2.7
  firewall-2-7 = mkCheck "firewall.2.7" (
    let
      firewall = fw true {
        services.nix-cache-discovery.openFirewall = true;
        services.nix-cache-discovery.allowedClients = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
      };
    in
    firewall.extraCommands == "" && firewall.extraInputRules != ""
  );

  # INVENTORY: firewall.3.1
  firewall-3-1 = mkCheck "firewall.3.1" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
          networking.interfaces.eth1.ipv4.addresses = [
            {
              address = "192.168.1.5";
              prefixLength = 24;
            }
          ];
        }).extraInputRules;
    in
    lib.hasInfix "192.168.1.5/24" rules && !lib.hasInfix "127.0.0.1" rules
  );

  # INVENTORY: firewall.3.2
  firewall-3-2 = mkCheck "firewall.3.2" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
          networking.interfaces.eth1.ipv4.addresses = [
            {
              address = "192.168.1.5";
              prefixLength = 24;
            }
          ];
          networking.interfaces.eth1.ipv6.addresses = [
            {
              address = "fd00::5";
              prefixLength = 64;
            }
          ];
        }).extraInputRules;
    in
    lib.hasInfix "ip saddr { 192.168.1.5/24 }" rules && lib.hasInfix "ip6 saddr { fd00::5/64 }" rules
  );

  # INVENTORY: firewall.3.3
  firewall-3-3 = mkCheck "firewall.3.3" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
          networking.interfaces.eth1.ipv4.addresses = [
            {
              address = "203.0.113.5";
              prefixLength = 24;
            }
          ];
          networking.interfaces.eth1.ipv6.addresses = [
            {
              address = "fd00::5";
              prefixLength = 64;
            }
          ];
        }).extraInputRules;
    in
    lib.hasInfix "fd00::5/64" rules && !lib.hasInfix "203.0.113.5/24" rules
  );

  # INVENTORY: firewall.3.4
  firewall-3-4 = mkCheck "firewall.3.4" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
          networking.interfaces.eth1.ipv4.addresses = [
            {
              address = "10.1.2.3";
              prefixLength = 8;
            }
            {
              address = "192.168.9.9";
              prefixLength = 16;
            }
            {
              address = "169.254.1.1";
              prefixLength = 16;
            }
            {
              address = "172.20.0.1";
              prefixLength = 16;
            }
          ];
        }).extraInputRules;
    in
    lib.all (prefix: lib.hasInfix prefix rules) [
      "10.1.2.3/8"
      "192.168.9.9/16"
      "169.254.1.1/16"
      "172.20.0.1/16"
    ]
  );

  # INVENTORY: firewall.3.5
  firewall-3-5 = mkCheck "firewall.3.5" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
          networking.interfaces.eth1.ipv6.addresses = [
            {
              address = "fc00::1";
              prefixLength = 64;
            }
            {
              address = "fd00::1";
              prefixLength = 64;
            }
            {
              address = "fe80::1";
              prefixLength = 64;
            }
            {
              address = "feb0::1";
              prefixLength = 64;
            }
          ];
        }).extraInputRules;
    in
    lib.all (prefix: lib.hasInfix prefix rules) [
      "fc00::1/64"
      "fd00::1/64"
      "fe80::1/64"
      "feb0::1/64"
    ]
  );

  # INVENTORY: firewall.3.6
  firewall-3-6 = mkCheck "firewall.3.6" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
          networking.interfaces.eth1.ipv4.addresses = [
            {
              address = "192.168.1.5";
              prefixLength = 24;
            }
          ];
          networking.interfaces.eth2.ipv4.addresses = [
            {
              address = "192.168.1.5";
              prefixLength = 24;
            }
          ];
        }).extraInputRules;
    in
    countInfix "192.168.1.5/24" rules == 1
  );

  # INVENTORY: firewall.3.7
  firewall-3-7 = mkCheck "firewall.3.7" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
          networking.interfaces.eth1.ipv4.addresses = [
            {
              address = "203.0.113.5";
              prefixLength = 24;
            }
          ];
          networking.interfaces.eth1.ipv6.addresses = [
            {
              address = "2001:db8::5";
              prefixLength = 64;
            }
          ];
        }).extraInputRules;
    in
    lib.all (prefix: lib.hasInfix prefix rules) [
      "10.0.0.0/8"
      "172.16.0.0/12"
      "192.168.0.0/16"
      "169.254.0.0/16"
      "fc00::/7"
      "fe80::/10"
    ]
  );

  # INVENTORY: firewall.3.8
  firewall-3-8 = mkCheck "firewall.3.8" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
          networking.interfaces.eth1.ipv4.addresses = [ ];
          networking.interfaces.eth2.ipv4.addresses = [
            {
              address = "192.168.4.4";
              prefixLength = 24;
            }
          ];
        }).extraInputRules;
    in
    lib.hasInfix "192.168.4.4/24" rules
  );

  # INVENTORY: firewall.4.1
  firewall-4-1 = mkCheck "firewall.4.1" (
    let
      base = {
        services.nix-cache-discovery.openFirewall = false;
        services.nix-cache-discovery.allowedClients = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
      };
      nft = fw true base;
      ipt = fw false base;
      baselineNft = (cfg { networking.nftables.enable = true; }).networking.firewall;
      baselineIpt = (cfg { networking.nftables.enable = false; }).networking.firewall;
    in
    nft.extraInputRules == ""
    && nft.extraCommands == baselineNft.extraCommands
    && nft.extraStopCommands == baselineNft.extraStopCommands
    && ipt.extraInputRules == ""
    && ipt.extraCommands == baselineIpt.extraCommands
    && ipt.extraStopCommands == baselineIpt.extraStopCommands
  );

  # INVENTORY: firewall.4.2
  firewall-4-2 = mkCheck "firewall.4.2" (
    let
      firewall = fw true {
        services.nix-cache-discovery.openFirewall = true;
        services.nix-cache-discovery.allowedClients = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
      };
      baseline = (cfg { networking.nftables.enable = true; }).networking.firewall;
    in
    firewall.extraInputRules != "" && firewall.extraCommands == baseline.extraCommands
  );

  # INVENTORY: firewall.4.3
  firewall-4-3 = mkCheck "firewall.4.3" (
    let
      firewall = fw false {
        services.nix-cache-discovery.openFirewall = true;
        services.nix-cache-discovery.allowedClients = [ "192.168.1.0/24" ];
        services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
      };
      baseline = (cfg { }).networking.firewall;
    in
    firewall.extraCommands != baseline.extraCommands
    && firewall.extraStopCommands != baseline.extraStopCommands
    && firewall.extraInputRules == baseline.extraInputRules
  );

  # INVENTORY: firewall.4.4
  firewall-4-4 = mkCheck "firewall.4.4" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = false;
          services.nix-cache-discovery.allowedClients = [ "10.0.0.0/8" ];
          services.nix-cache-discovery.discovery.ranges = [ "192.168.1.0/24" ];
        }).extraInputRules;
    in
    lib.hasInfix "10.0.0.0/8" rules && !lib.hasInfix "192.168.1.0/24" rules
  );

  # INVENTORY: firewall.4.5
  firewall-4-5 = mkCheck "firewall.4.5" (
    let
      rules =
        (fw true {
          services.nix-cache-discovery.openFirewall = true;
          services.nix-cache-discovery.discovery.auto = true;
          services.nix-cache-discovery.allowedClients = [ "10.0.0.0/8" ];
          networking.interfaces.eth1.ipv4.addresses = [
            {
              address = "192.168.7.7";
              prefixLength = 24;
            }
          ];
        }).extraInputRules;
    in
    lib.hasInfix "192.168.7.7/24" rules && !lib.hasInfix "10.0.0.0/8" rules
  );

  # INVENTORY: firewall.4.6
  firewall-4-6 = mkCheck "firewall.4.6" (
    let
      closed =
        (cfg (withEnable {
          services.nix-cache-discovery.openFirewall = false;
        })).networking.firewall;
      baseline = (cfg { }).networking.firewall;
    in
    closed.extraInputRules == baseline.extraInputRules
    && closed.extraCommands == baseline.extraCommands
    && closed.extraStopCommands == baseline.extraStopCommands
  );

  # INVENTORY: docs.5.6
  docs-5-6 = scriptCheck "docs.5.6" [ pkgs.go ] ''
    cp -r ${source}/. work
    chmod -R u+w work
    cd work
    export GOCACHE=$TMPDIR/go-cache
    export GOPATH=$TMPDIR/go
    export GOTOOLCHAIN=local
    go list ./... > packages.txt
    module=$(cut -d' ' -f2 go.mod)
    if grep -v "^$module" packages.txt; then
      echo "docs.5.6: package outside the tested module" >&2
      exit 1
    fi
    touch $out
  '';
}
