{ pkgs, lib, config, ... }:

{
  # https://devenv.sh/basics/
  env.SOULSOLID_CONFIG_PATH = "./config.yaml";

  # https://devenv.sh/packages/
  packages = [
    pkgs.tailwindcss
    pkgs.chromaprint # fpcalc, used for audio fingerprinting
    pkgs.ffmpeg # ffmpeg and ffprobe, which fingerprint files fpcalc cannot decode
    pkgs.flac
    pkgs.id3v2
    pkgs.gotestsum
  ];

  # https://devenv.sh/languages/
  languages.go.enable = true;

  languages.javascript = {
    enable = true;
    package = pkgs.nodejs_24;
    npm = {
      enable = true;
      install.enable = true; # runs `npm install` (= `npm ci` when a lockfile exists)
    };
  };

  # https://devenv.sh/scripts/
  scripts.build-assets.exec = ''
    npm run build:css
    npm run build:assets
    npm run copy:deps
  '';

  # https://devenv.sh/outputs/
  # Build with: devenv build
  outputs.soulsolid =
    let
      # Listed explicitly so that local data (.env, databases, music) stays out of the Nix store.
      src = lib.fileset.toSource {
        root = ./.;
        fileset = lib.fileset.unions [
          ./go.mod
          ./go.sum
          ./src
          ./views
          ./public
          ./package.json
          ./package-lock.json
          ./postcss.config.js
          ./tailwind.config.js
        ];
      };

      assets = pkgs.buildNpmPackage {
        pname = "soulsolid-assets";
        version = "1.0.0";
        inherit src;
        nodejs = pkgs.nodejs_24;
        npmDeps = pkgs.importNpmLock { npmRoot = src; };
        npmConfigHook = pkgs.importNpmLock.npmConfigHook;
        installPhase = "cp -r public $out";
      };
    in
    pkgs.buildGoModule {
      pname = "soulsolid";
      version = "1.0.0";
      inherit src;
      go = config.languages.go.package;
      vendorHash = "sha256-hKKbEYiK+BK4BeRMk31GQ3dsfXDMPTXMDnkwVjLHucc=";
      subPackages = [ "src" ];
      doCheck = false; # tests run with `devenv test`
      postInstall = ''
        mv $out/bin/src $out/bin/soulsolid
        mkdir -p $out/share/soulsolid
        cp -r views $out/share/soulsolid/
        cp -r ${assets} $out/share/soulsolid/public
      '';
    };

  # Run with: devenv shell -- unit-tests [packages]
  scripts.unit-tests.exec = ''
    # A host LD_LIBRARY_PATH can stop the Nix ffmpeg from loading.
    env -u LD_LIBRARY_PATH gotestsum --format testname -- "''${@:-./src/...}"
  '';

  # https://devenv.sh/tests/
  # Run with: devenv test (add --verbose to see the output of passing tests)
  enterTest = ''
    unit-tests
  '';

  # https://devenv.sh/processes/
  # Run with: devenv up
  # Left out of `devenv test`, which would otherwise start it.
  processes = lib.optionalAttrs (!config.devenv.isTesting) {
    soulsolid.exec = "npm run dev";
  };

  # https://devenv.sh/basics/
  enterShell = ''
    build-assets
  '';
}
