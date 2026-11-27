{
  description = "Ambiente de desenvolvimento do Norte";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      eachSystem = nixpkgs.lib.genAttrs systems;
    in {
      devShells = eachSystem (system:
        let pkgs = import nixpkgs { inherit system; };
        in {
          default = pkgs.mkShell {
            packages = with pkgs; [ go nodejs_22 git gnumake ];
            shellHook = ''
              echo "Norte dev shell — Go $(go version | cut -d' ' -f3), Node $(node --version)"
              echo "Use 'make help' to see the project commands."
            '';
          };
        });
    };
  }
