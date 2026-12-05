{ ... }:

{
  sops = {
    defaultSopsFile = ../../secrets/plain-cloud-fort.yaml;
    age.sshKeyPaths = [ "/etc/ssh/ssh_host_ed25519_key" ];

    secrets.wireguard-private-key = {
      mode = "0400";
      owner = "root";
    };
  };
}
