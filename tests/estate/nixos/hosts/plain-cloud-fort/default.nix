{ inputs, lib, ... }:

{
  imports = [
    inputs.forts.nixosModules.runtime-linode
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

  networking.hostName = "plain-cloud-fort";
  sfi.estate.root = ../../..;

  sfi.shell.enable = true;
  sfi.ops.console.enable = true;
  sfi.ops.admin.enable = false;

  services.openssh.settings.PermitRootLogin = lib.mkForce "no";
  services.resolved.enable = true;

  sfi.auto-rebuild.enable = true;
  sfi.auto-rebuild.repoUrl = "ssh://git@gitea.zen.lofi:30022/sfi/fixture-estate.git";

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
