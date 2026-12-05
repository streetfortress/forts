{ inputs, lib, ... }:

{
  imports = [
    inputs.forts.nixosModules.runtime-linode
    ./secrets.nix
    inputs.forts.nixosModules.k3s-server
    inputs.forts.nixosModules.wireguard
    inputs.forts.nixosModules.hardened
    inputs.forts.nixosModules.ops-account
    inputs.forts.nixosModules.flux-bootstrap
    inputs.forts.nixosModules.auto-rebuild
    inputs.forts.nixosModules.shell
    inputs.forts.nixosModules.ops-console
  ];

  networking.hostName = "public-fort";
  sfi.estate.root = ../../..;

  sfi.shell.enable = true;
  sfi.ops.console.enable = true;
  sfi.ops.admin.enable = false;

  services.openssh.settings.PermitRootLogin = lib.mkForce "no";
  services.resolved.enable = true;

  sfi.flux-bootstrap = {
    enable = true;
    cluster = "public-fort";
  };

  sfi.auto-rebuild.enable = true;
  sfi.auto-rebuild.repoUrl = "https://github.com/acme/public-estate.git";
  sfi.k3s.datastore = "sqlite";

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
