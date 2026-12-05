{ inputs, ... }:

{
  imports = [
    inputs.forts.nixosModules.runtime-qemu
    ./secrets.nix
    inputs.forts.nixosModules.estate
    inputs.forts.nixosModules.wireguard
    inputs.forts.nixosModules.metrics
    inputs.forts.nixosModules.lab-dns
    inputs.forts.nixosModules.hardened
    inputs.forts.nixosModules.ops-account
    inputs.forts.nixosModules.shell
    inputs.forts.nixosModules.ops-console
    inputs.forts.nixosModules.auto-rebuild
  ];

  networking.hostName = "plain-fort";
  sfi.estate.root = ../../..;

  sfi.shell.enable = true;
  sfi.ops.console.enable = true;
  sfi.ops.admin.enable = false;

  sfi.auto-rebuild.enable = true;
  sfi.auto-rebuild.repoUrl = "ssh://git@gitea.zen.lofi:30022/sfi/fixture-estate.git";

  networking.useDHCP = false;
  systemd.network.enable = true;
  systemd.network.networks."10-lan" = {
    matchConfig.Name = "en*";
    address = [ "10.0.0.96/24" ];
    gateway = [ "10.0.0.1" ];
    dns = [ "10.0.0.2" "8.8.8.8" ];
  };

  zramSwap = {
    enable = true;
    memoryPercent = 50;
  };
  boot.kernel.sysctl = {
    "vm.swappiness" = 180;
    "vm.page-cluster" = 0;
  };

  system.stateVersion = "25.11";
}
