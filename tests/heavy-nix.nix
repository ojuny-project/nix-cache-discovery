{
  self,
  pkgs,
  lib,
  bundlers,
}:
let
  system = pkgs.stdenv.hostPlatform.system;
  package = self.packages.${system}.default;
  port = 5000;

  hello = pkgs.hello;
  helloPath = toString hello;
  helloHash = builtins.substring 0 32 (baseNameOf helloPath);

  staticBusybox = pkgs.pkgsStatic.busybox;
  appImageBundle = bundlers.bundlers.${system}.toAppImage package;

  baseNode = lib: address: {
    virtualisation.vlans = [ 1 ];
    networking = {
      useDHCP = false;
      firewall.enable = false;
      interfaces.eth1.ipv4.addresses = lib.mkForce (
        if address == null then
          [ ]
        else
          [
            {
              inherit address;
              prefixLength = 24;
            }
          ]
      );
      interfaces.eth1.ipv6.addresses = lib.mkForce [ ];
    };
    environment.systemPackages = [
      pkgs.curl
      pkgs.iproute2
      hello
    ];
  };

  mkNode =
    {
      address ? null,
      extra ? { },
    }:
    { lib, ... }:
    lib.recursiveUpdate (baseNode lib address) extra;

  cliArgs = flags: lib.concatStringsSep " " flags;

  commonCliArgs = [
    "--host"
    "0.0.0.0"
    "--port"
    (toString port)
    "--store"
    "daemon"
    "--discovery-timeout"
    "1500ms"
    "--discovery-workers"
    "256"
    "--proxy-timeout"
    "30s"
    "--proxy-retries"
    "3"
    "--proxy-wait"
    "120s"
    "--fallback-substituter"
    "https://cache.nixos.org"
    "--verify-fallback-signatures=true"
    "--public-ip-url"
    "https://api.ipify.org"
    "--trust-check-interval"
    "60s"
  ];

  mkCliNode =
    {
      address ? null,
      args,
      extra ? { },
    }:
    { lib, ... }:
    lib.recursiveUpdate (baseNode lib address) (
      lib.recursiveUpdate {
        systemd.services.ncd-cli = {
          wantedBy = [ "multi-user.target" ];
          wants = [ "nix-daemon.service" ];
          after = [ "nix-daemon.service" ];
          serviceConfig = {
            ExecStart = "${package}/bin/nix-cache-discovery ${args}";
            Restart = "always";
            RestartSec = "1s";
          };
        };
      } extra
    );

  mkTest =
    name: nodes: testScript:
    pkgs.testers.nixosTest {
      inherit name nodes testScript;
    };

  retryWrapper = pkgs.writeShellScript "ncd-retry-wrapper" ''
    if [ ! -e /run/ncd-retry/failed ]; then
      : > /run/ncd-retry/failed
      exit 1
    fi

    exec ${package}/bin/nix-cache-discovery \
      --host 0.0.0.0 \
      --port ${toString port} \
      --store daemon \
      --allowed-clients 192.168.1.0/24 \
      --discovery-range 192.168.1.0/24 \
      --discovery-interval 5s \
      --discovery-timeout 1500ms \
      --discovery-workers 256 \
      --proxy-timeout 30s \
      --proxy-retries 3 \
      --proxy-wait 120s \
      --fallback-substituter https://cache.nixos.org \
      --verify-fallback-signatures=true \
      --public-ip-url https://api.ipify.org \
      --trust-check-interval 60s
  '';
in
{
  # INVENTORY: module.12.8
  stage5-module-12-8 =
    mkTest "stage5-module-12-8"
      {
        node = mkNode {
          address = "192.168.1.2";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery = {
                auto = true;
                ranges = [ "10.0.0.0/8" ];
                interval = 1;
              };
            };
          };
        };
      }
      ''
        start_all()

        node.wait_for_unit("nix-cache-discovery.service")
        node.wait_for_open_port(${toString port})
        node.wait_until_succeeds(
            "journalctl -u nix-cache-discovery -o cat --no-pager | grep -q 'starting cache'",
            timeout=30,
        )
        line = node.succeed(
            "journalctl -u nix-cache-discovery -o cat --no-pager | grep 'starting cache' | tail -n 1"
        )
        fields = {}
        for token in line.split():
            if "=" in token:
                key, value = token.split("=", 1)
                fields[key] = value
        assert "192.168.1.0/24" in fields["ranges"], line
        assert "192.168.1.0/24" in fields["allowedClients"], line
        assert "10.0.0.0/8" not in line, line
      '';

  # INVENTORY: module.13.4
  stage5-module-13-4 =
    mkTest "stage5-module-13-4"
      {
        node = mkNode {
          address = null;
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery = {
                auto = true;
                ranges = [ ];
              };
            };
          };
        };
      }
      ''
        start_all()

        node.wait_for_unit("nix-cache-discovery.service")
        node.wait_until_succeeds(
            "test $(journalctl -u nix-cache-discovery -o cat --no-pager | grep -c 'automatic discovery found no usable local prefix, waiting for a network connection') -ge 2",
            timeout=35,
        )
        node.succeed("command -v ss")
        node.fail("ss -ltn | grep -q ':${toString port}'")
      '';

  # INVENTORY: module.13.5
  stage5-module-13-5 =
    mkTest "stage5-module-13-5"
      {
        node = mkNode {
          address = "192.168.1.2";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery = {
                auto = true;
                ranges = [ ];
                interval = 1;
              };
            };
          };
        };
      }
      ''
        start_all()

        node.wait_for_unit("nix-cache-discovery.service")
        node.wait_for_open_port(${toString port})
        node.wait_until_succeeds(
            "journalctl -u nix-cache-discovery -o cat --no-pager | grep -q 'starting cache'",
            timeout=30,
        )
        line = node.succeed(
            "journalctl -u nix-cache-discovery -o cat --no-pager | grep 'starting cache' | tail -n 1"
        )
        fields = {}
        for token in line.split():
            if "=" in token:
                key, value = token.split("=", 1)
                fields[key] = value
        assert "192.168.1.0/24" in fields["ranges"], line
        assert "192.168.1.0/24" in fields["allowedClients"], line
      '';

  # INVENTORY: module.13.6
  stage5-module-13-6 =
    mkTest "stage5-module-13-6"
      {
        server = mkNode {
          address = "192.168.1.1";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              allowedClients = [
                "192.168.1.0/24"
                "192.168.2.0/24"
              ];
              discovery = {
                ranges = [
                  "192.168.1.0/24"
                  "192.168.2.0/24"
                ];
                interval = 1;
              };
            };
          };
        };
        client = mkNode {
          address = "192.168.1.2";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery = {
                auto = true;
                ranges = [ ];
                interval = 1;
              };
            };
          };
        };
      }
      ''
        start_all()

        for machine in (server, client):
            machine.wait_for_unit("nix-cache-discovery.service")
            machine.wait_for_open_port(${toString port})

        pid = client.succeed("systemctl show -p MainPID --value nix-cache-discovery").strip()

        server.succeed("ip addr flush dev eth1 && ip addr add 192.168.2.1/24 dev eth1 && ip link set eth1 up")
        client.succeed("ip addr flush dev eth1 && ip addr add 192.168.2.2/24 dev eth1 && ip link set eth1 up")

        client.wait_until_succeeds(
            "curl -sf http://127.0.0.1:${toString port}/.nix-cache-discovery/v1/status | grep -q '192.168.2.1'",
            timeout=35,
        )
        assert client.succeed("systemctl show -p MainPID --value nix-cache-discovery").strip() == pid
      '';

  # INVENTORY: systemd.7.3
  stage5-systemd-7-3 =
    mkTest "stage5-systemd-7-3"
      {
        node = mkNode {
          address = "192.168.1.2";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery.ranges = [ "192.168.1.0/24" ];
              discovery.interval = 1;
            };
          };
        };
      }
      ''
        start_all()

        node.wait_for_unit("nix-cache-discovery.service")
        node.wait_for_open_port(${toString port})
        old = node.succeed("systemctl show -p MainPID --value nix-cache-discovery").strip()

        node.succeed("systemctl kill -s SIGKILL nix-cache-discovery")
        node.wait_until_succeeds(
            "test \"$(systemctl show -p MainPID --value nix-cache-discovery)\" != \"{}\" && test \"$(systemctl is-active nix-cache-discovery)\" = active".format(old),
            timeout=35,
        )
        node.wait_for_open_port(${toString port})
        node.succeed("curl -sf http://127.0.0.1:${toString port}/nix-cache-info | grep -q 'Priority: 30'")
      '';

  # INVENTORY: systemd.7.4
  stage5-systemd-7-4 =
    mkTest "stage5-systemd-7-4"
      {
        node = mkNode {
          address = "192.168.1.2";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery.ranges = [ "192.168.1.0/24" ];
              discovery.interval = 1;
            };
          };
        };
      }
      ''
        start_all()

        node.wait_for_unit("nix-cache-discovery.service")
        node.wait_for_open_port(${toString port})
        old = node.succeed("systemctl show -p MainPID --value nix-cache-discovery").strip()

        node.succeed("systemctl kill -s SIGTERM nix-cache-discovery")
        node.wait_until_succeeds(
            "test \"$(systemctl show -p MainPID --value nix-cache-discovery)\" != \"{}\" && test \"$(systemctl is-active nix-cache-discovery)\" = active".format(old),
            timeout=35,
        )
        node.wait_for_open_port(${toString port})
        node.succeed("curl -sf http://127.0.0.1:${toString port}/nix-cache-info | grep -q 'Priority: 30'")
      '';

  # INVENTORY: systemd.7.5
  stage5-systemd-7-5 =
    mkTest "stage5-systemd-7-5"
      {
        node = mkNode {
          address = "192.168.1.2";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery.ranges = [ "192.168.1.0/24" ];
              discovery.interval = 1;
            };
          };
        };
      }
      ''
        start_all()

        node.wait_for_unit("nix-cache-discovery.service")
        node.wait_for_open_port(${toString port})
        node.succeed("systemctl stop nix-cache-discovery")
        node.succeed("test \"$(systemctl is-active nix-cache-discovery)\" = inactive")
        node.succeed("sleep 7")
        node.succeed("test \"$(systemctl is-active nix-cache-discovery)\" = inactive")
      '';

  # INVENTORY: systemd.7.6
  stage5-systemd-7-6 =
    mkTest "stage5-systemd-7-6"
      {
        node =
          { lib, ... }:
          lib.recursiveUpdate (baseNode lib "192.168.1.2") {
            imports = [ ../nix/module.nix ];
            systemd.tmpfiles.rules = [
              "d /run/ncd-retry 0755 nix-cache-discovery nix-cache-discovery -"
            ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery.ranges = [ "192.168.1.0/24" ];
              discovery.interval = 1;
            };
            systemd.services.nix-cache-discovery.serviceConfig.ExecStart = lib.mkForce "${retryWrapper}";
          };
      }
      ''
        start_all()

        node.wait_for_unit("nix-cache-discovery.service", timeout=60)
        node.wait_for_open_port(${toString port})
        node.succeed("test -e /run/ncd-retry/failed")
        node.succeed("curl -sf http://127.0.0.1:${toString port}/nix-cache-info | grep -q 'Priority: 30'")
      '';

  # INVENTORY: systemd.8.7
  stage5-systemd-8-7 =
    mkTest "stage5-systemd-8-7"
      {
        node = mkNode {
          address = "192.168.1.2";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery.ranges = [ "192.168.1.0/24" ];
              discovery.interval = 1;
            };
          };
        };
      }
      ''
        start_all()

        node.wait_for_unit("nix-cache-discovery.service")
        node.wait_for_open_port(${toString port})
        node.succeed("touch /tmp/ncd-marker")
        node.succeed("sleep 1")
        node.succeed("systemctl restart nix-cache-discovery")
        node.wait_for_unit("nix-cache-discovery.service")
        node.wait_for_open_port(${toString port})
        node.succeed("curl -sf http://127.0.0.1:${toString port}/${helloHash}.narinfo | grep -q 'StorePath: ${helloPath}'")
        node.succeed("test \"$(systemctl show -p PrivateTmp --value nix-cache-discovery)\" = yes")
        created = node.succeed(
            "find /var/lib /var/cache /root /home -xdev -newer /tmp/ncd-marker -not -path '/var/lib/systemd/*' -not -path '/var/lib/nixos/*' -print"
        )
        assert created.strip() == "", created
        node.succeed("test ! -e /var/lib/nix-cache-discovery")
      '';

  # INVENTORY: cli.19.1
  stage5-cli-19-1 =
    mkTest "stage5-cli-19-1"
      {
        node = mkCliNode {
          address = null;
          args = cliArgs (
            commonCliArgs
            ++ [
              "--discovery-auto"
              "--discovery-interval"
              "1s"
            ]
          );
        };
      }
      ''
        start_all()

        node.wait_for_unit("ncd-cli.service")
        node.wait_until_succeeds(
            "test $(journalctl -u ncd-cli -o cat --no-pager | grep -c 'automatic discovery found no usable local prefix, waiting for a network connection') -ge 2",
            timeout=35,
        )
        node.succeed("command -v ss")
        node.fail("ss -ltn | grep -q ':${toString port}'")
      '';

  # INVENTORY: cli.19.2
  stage5-cli-19-2 =
    mkTest "stage5-cli-19-2"
      {
        node = mkCliNode {
          address = "192.168.1.2";
          args = cliArgs (
            commonCliArgs
            ++ [
              "--discovery-auto"
              "--discovery-interval"
              "1s"
            ]
          );
        };
      }
      ''
        start_all()

        node.wait_for_unit("ncd-cli.service")
        node.wait_for_open_port(${toString port})
        node.wait_until_succeeds(
            "journalctl -u ncd-cli -o cat --no-pager | grep -q 'starting cache'",
            timeout=30,
        )
        line = node.succeed("journalctl -u ncd-cli -o cat --no-pager | grep 'starting cache' | tail -n 1")
        fields = {}
        for token in line.split():
            if "=" in token:
                key, value = token.split("=", 1)
                fields[key] = value
        assert "192.168.1.0/24" in fields["ranges"], line
        assert "192.168.1.0/24" in fields["allowedClients"], line
      '';

  # INVENTORY: cli.19.3
  stage5-cli-19-3 =
    mkTest "stage5-cli-19-3"
      {
        node = mkCliNode {
          address = "192.168.1.2";
          args = cliArgs (
            commonCliArgs
            ++ [
              "--discovery-auto"
              "--discovery-interval"
              "1s"
              "--discovery-range"
              "10.0.0.0/8"
              "--allowed-clients"
              "10.0.0.0/8"
            ]
          );
        };
      }
      ''
        start_all()

        node.wait_for_unit("ncd-cli.service")
        node.wait_for_open_port(${toString port})
        node.wait_until_succeeds(
            "journalctl -u ncd-cli -o cat --no-pager | grep -q 'starting cache'",
            timeout=30,
        )
        line = node.succeed("journalctl -u ncd-cli -o cat --no-pager | grep 'starting cache' | tail -n 1")
        assert "192.168.1.0/24" in line, line
        assert "10.0.0.0/8" not in line, line
      '';

  # INVENTORY: cli.19.4
  stage5-cli-19-4 =
    mkTest "stage5-cli-19-4"
      {
        server = mkNode {
          address = "192.168.1.1";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              allowedClients = [
                "192.168.1.0/24"
                "192.168.2.0/24"
              ];
              discovery = {
                ranges = [
                  "192.168.1.0/24"
                  "192.168.2.0/24"
                ];
                interval = 1;
              };
            };
          };
        };
        client = mkCliNode {
          address = "192.168.1.2";
          args = cliArgs (
            commonCliArgs
            ++ [
              "--discovery-auto"
              "--discovery-interval"
              "1s"
            ]
          );
        };
      }
      ''
        start_all()

        server.wait_for_unit("nix-cache-discovery.service")
        client.wait_for_unit("ncd-cli.service")
        for machine in (server, client):
            machine.wait_for_open_port(${toString port})

        pid = client.succeed("systemctl show -p MainPID --value ncd-cli").strip()

        server.succeed("ip addr flush dev eth1 && ip addr add 192.168.2.1/24 dev eth1 && ip link set eth1 up")
        client.succeed("ip addr flush dev eth1 && ip addr add 192.168.2.2/24 dev eth1 && ip link set eth1 up")

        client.wait_until_succeeds(
            "curl -sf http://127.0.0.1:${toString port}/.nix-cache-discovery/v1/status | grep -q '192.168.2.1'",
            timeout=35,
        )
        assert client.succeed("systemctl show -p MainPID --value ncd-cli").strip() == pid
      '';

  # INVENTORY: cli.19.5
  stage5-cli-19-5 =
    mkTest "stage5-cli-19-5"
      {
        server = mkNode {
          address = "192.168.1.1";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery.ranges = [ "192.168.1.0/24" ];
              discovery.interval = 1;
            };
          };
        };
        client = mkCliNode {
          address = "192.168.1.2";
          args = cliArgs (
            commonCliArgs
            ++ [
              "--discovery-auto"
              "--discovery-interval"
              "1s"
              "--log-level"
              "debug"
            ]
          );
        };
      }
      ''
        start_all()

        server.wait_for_unit("nix-cache-discovery.service")
        client.wait_for_unit("ncd-cli.service")
        client.wait_for_open_port(${toString port})
        client.wait_until_succeeds(
            "curl -sf http://127.0.0.1:${toString port}/.nix-cache-discovery/v1/status | grep -q '192.168.1.1'",
            timeout=25,
        )

        client.succeed("ip link set eth1 down")
        client.wait_until_succeeds(
            "journalctl -u ncd-cli -o cat --no-pager | grep -q 'lost the local network prefix, holding requests until it returns'",
            timeout=30,
        )
        client.wait_until_succeeds(
            "journalctl -u ncd-cli -o cat --no-pager | grep 'discovery scan finished' | grep -q 'targets=0'",
            timeout=20,
        )
        client.succeed("sleep 2")
        status = client.succeed("curl -sf http://127.0.0.1:${toString port}/.nix-cache-discovery/v1/status")
        assert "192.168.1.1" not in status, status
      '';

  # INVENTORY: cli.19.6
  stage5-cli-19-6 =
    mkTest "stage5-cli-19-6"
      {
        server = mkNode {
          address = "10.0.0.1";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              allowedClients = [
                "10.0.0.0/24"
                "192.168.1.0/24"
              ];
              discovery.ranges = [ "10.0.0.0/24" ];
              discovery.interval = 1;
            };
          };
        };
        client = mkCliNode {
          address = "192.168.1.2";
          args = cliArgs (
            commonCliArgs
            ++ [
              "--discovery-auto"
              "--discovery-interval"
              "60s"
              "--log-level"
              "debug"
            ]
          );
        };
      }
      ''
        start_all()

        server.wait_for_unit("nix-cache-discovery.service")
        client.wait_for_unit("ncd-cli.service")
        client.wait_for_open_port(${toString port})
        assert "192.168.1.1" not in client.succeed(
            "curl -sf http://127.0.0.1:${toString port}/.nix-cache-discovery/v1/status"
        )

        client.succeed("ip link set eth1 down")
        client.wait_until_succeeds(
            "journalctl -u ncd-cli -o cat --no-pager | grep -q 'lost the local network prefix, holding requests until it returns'",
            timeout=30,
        )

        server.succeed("ip addr flush dev eth1 && ip addr add 192.168.1.1/24 dev eth1 && ip link set eth1 up")
        client.succeed("ip link set eth1 up")
        client.wait_until_succeeds(
            "journalctl -u ncd-cli -o cat --no-pager | grep -q 'local network prefix is back'",
            timeout=30,
        )
        client.wait_until_succeeds(
            "curl -sf http://127.0.0.1:${toString port}/.nix-cache-discovery/v1/status | grep -q '192.168.1.1'",
            timeout=15,
        )
      '';

  # INVENTORY: cli.19.7
  stage5-cli-19-7 =
    mkTest "stage5-cli-19-7"
      {
        server = mkNode {
          address = "192.168.1.1";
          extra = {
            imports = [ ../nix/module.nix ];
            services.nix-cache-discovery = {
              enable = true;
              port = port;
              discovery.ranges = [ "192.168.1.0/24" ];
              discovery.interval = 1;
            };
          };
        };
        client = mkCliNode {
          address = "192.168.1.2";
          args = cliArgs (
            commonCliArgs
            ++ [
              "--discovery-range"
              "192.168.1.0/24"
              "--allowed-clients"
              "192.168.1.0/24"
              "--discovery-interval"
              "1s"
              "--log-level"
              "debug"
            ]
          );
        };
      }
      ''
        start_all()

        server.wait_for_unit("nix-cache-discovery.service")
        client.wait_for_unit("ncd-cli.service")
        client.wait_for_open_port(${toString port})
        client.wait_until_succeeds(
            "curl -sf http://127.0.0.1:${toString port}/.nix-cache-discovery/v1/status | grep -q '192.168.1.1'",
            timeout=25,
        )
        pid = client.succeed("systemctl show -p MainPID --value ncd-cli").strip()

        client.succeed("ip addr flush dev eth1 && ip addr add 192.168.2.2/24 dev eth1 && ip link set eth1 up")
        client.succeed("sleep 4")

        journal = client.succeed("journalctl -u ncd-cli -o cat --no-pager")
        assert "lost the local network prefix" not in journal
        assert "local network prefix is back" not in journal
        assert client.succeed("systemctl show -p MainPID --value ncd-cli").strip() == pid
        last_scan = client.succeed(
            "journalctl -u ncd-cli -o cat --no-pager | grep 'discovery scan finished' | tail -n 1"
        )
        assert "targets=0" not in last_scan, last_scan
      '';

  # INVENTORY: cli.19.8
  stage5-cli-19-8 =
    mkTest "stage5-cli-19-8"
      {
        node = mkCliNode {
          address = null;
          args = cliArgs (
            commonCliArgs
            ++ [
              "--discovery-auto"
              "--discovery-interval"
              "1s"
            ]
          );
        };
      }
      ''
        start_all()

        node.wait_for_unit("ncd-cli.service")
        node.wait_until_succeeds(
            "test $(journalctl -u ncd-cli -o cat --no-pager | grep -c 'automatic discovery found no usable local prefix, waiting for a network connection') -ge 4",
            timeout=50,
        )
        node.succeed(
            "journalctl -u ncd-cli -o short-unix --no-pager | grep 'automatic discovery found no usable local prefix' | awk '{print $1}' > /tmp/ncd-stamps"
        )
        node.succeed("awk 'NR>1 { d=$1-p; if (d < 9 || d > 11) exit 1 } { p=$1 }' /tmp/ncd-stamps")
      '';

  # INVENTORY: release.4.4
  stage5-release-4-4 =
    mkTest "stage5-release-4-4"
      {
        node = {
          virtualisation.vlans = [ 1 ];
          networking = {
            useDHCP = false;
            firewall.enable = false;
            interfaces.eth1.ipv4.addresses = lib.mkForce [
              {
                address = "192.168.1.2";
                prefixLength = 24;
              }
            ];
          };
          environment.systemPackages = [
            pkgs.curl
            pkgs.util-linux
          ];
        };
      }
      ''
        start_all()

        node.succeed("mkdir -p /tmp/ncd-root/bin /tmp/ncd-root/tmp /tmp/ncd-root/proc /tmp/ncd-root/dev /tmp/ncd-root/etc /tmp/ncd-root/nix /tmp/ncd-root/var/tmp")
        node.succeed("printf 'root:x:0:0:root:/root:/bin/sh\\n' > /tmp/ncd-root/etc/passwd")
        node.succeed("printf 'root:x:0:\\n' > /tmp/ncd-root/etc/group")
        node.succeed("cp ${staticBusybox}/bin/busybox /tmp/ncd-root/bin/busybox")
        node.succeed("ln -s busybox /tmp/ncd-root/bin/sh")
        node.succeed("cp ${appImageBundle} /tmp/ncd-root/nix-cache-discovery.AppImage")
        node.succeed("chmod +x /tmp/ncd-root/nix-cache-discovery.AppImage /tmp/ncd-root/bin/busybox")
        node.succeed("mknod /tmp/ncd-root/dev/null c 1 3 || true")
        node.succeed("mount -t proc proc /tmp/ncd-root/proc")
        node.succeed(
            "chroot /tmp/ncd-root /bin/sh -c 'APPIMAGE_EXTRACT_AND_RUN=1 /nix-cache-discovery.AppImage --help'"
        )
      '';
}
