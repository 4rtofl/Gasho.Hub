//! How this gasho-hub was installed: built from a clone of the repository (cargo), or by install.sh (`gasho-hub
//! install`) in a folder of its own per version (see Layout), which Gasho can update. Modeled on gasho-daemon's
//! (4rtofl/Gasho.Daemon, daemon/src/install.rs). The folders, the files beside them and the service's command are shared
//! with the TypeScript gasho-hub (npm's 0.y.z, install.ts and launcher.ts of 4rtofl/Gasho 3cbef57), so that either can
//! run from what the other set up: a folder of `versions` holds a release of the Rust one flat (gasho-hub and web/ side
//! by side, as its tarball has them), or the npm package of the TypeScript one (node_modules/@4rtofl/gasho-hub).
use std::path::{Component, Path, PathBuf};

/// The TypeScript gasho-hub's npm package (0.y.z), as a folder of `versions` holds it.
pub const TS_PACKAGE: &str = "@4rtofl/gasho-hub";
/// The program of a release (and, beside it, the screen in web/).
pub const PROGRAM: &str = "gasho-hub";
/// The screen of a release, beside the program.
pub const WEB: &str = "web";

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Install {
    /// Built from a clone of the repository (or run from where install.sh unpacked it): the program as it is.
    Repo { program: PathBuf },
    /// Installed by `gasho-hub install` (or by an update) in `versions/<version>` of the layout.
    Managed { version: String },
}

/// Where `gasho-hub install` and updates put gasho-hub: each version in a folder of its own (versions/1.0.0/, flat),
/// and `current`, a link to the one the service runs. Switching versions changes the link alone; the service's file
/// stays as it is. The database, the plugins and the caches are not here (config.rs).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Layout {
    pub root: PathBuf,
    pub versions: PathBuf,
    /// The link to the version in use (versions/<version>).
    pub current: PathBuf,
    /// The TypeScript gasho-hub's launcher (lib/launcher.js of its last version that started well): what the service
    /// runs when `current` is a TypeScript version.
    pub launcher: PathBuf,
    /// The last update that went through: { from, to, at }.
    pub update_file: PathBuf,
    /// An update on trial: { from, to, at, starts }.
    pub trial_file: PathBuf,
    /// The last update that went back by itself: { from, to, error, at }.
    pub rollback_file: PathBuf,
    /// Why the version on trial ended: { message, at }.
    pub last_error_file: PathBuf,
}

/// The layout under GASHO_HUB_HOME, else under $XDG_DATA_HOME/gasho/hub (~/.local/share/gasho/hub), as the TypeScript
/// gasho-hub's layoutOf.
pub fn layout_of() -> Layout {
    let root = match std::env::var_os("GASHO_HUB_HOME") {
        Some(r) if !r.is_empty() => PathBuf::from(r),
        _ => match std::env::var_os("XDG_DATA_HOME") {
            Some(x) if !x.is_empty() => PathBuf::from(x),
            _ => home_dir().join(".local").join("share"),
        }
        .join("gasho")
        .join("hub"),
    };
    layout_in(&root)
}

pub fn layout_in(root: &Path) -> Layout {
    let at = |name: &str| root.join(name);
    Layout {
        root: root.to_path_buf(),
        versions: at("versions"),
        current: at("current"),
        launcher: at("launcher.mjs"),
        update_file: at("update.json"),
        trial_file: at("trial.json"),
        rollback_file: at("rollback.json"),
        last_error_file: at("last-error.json"),
    }
}

pub fn home_dir() -> PathBuf {
    std::env::var_os("HOME").map(PathBuf::from).unwrap_or_default()
}

/// A version as a release (and the npm registry) has it, and as a folder of `versions` is named: x.y.z.
pub fn is_version(s: &str) -> bool {
    crate::latest::is_version(s)
}

pub fn version_dir(layout: &Layout, version: &str) -> PathBuf {
    layout.versions.join(version)
}

/// The TypeScript gasho-hub's package in a folder of `versions`, and its files.
pub fn ts_package_in(dir: &Path) -> PathBuf {
    TS_PACKAGE.split('/').fold(dir.join("node_modules"), |p, s| p.join(s))
}

pub fn cli_in(dir: &Path) -> PathBuf {
    ts_package_in(dir).join("lib").join("cli.js")
}

pub fn ts_launcher_in(dir: &Path) -> PathBuf {
    ts_package_in(dir).join("lib").join("launcher.js")
}

/// gasho-hub in a folder of `versions` (or wherever a release is unpacked).
pub fn binary_in(dir: &Path) -> PathBuf {
    dir.join(PROGRAM)
}

/// Whether a file may be run (`fs.accessSync(file, X_OK)`).
pub fn executable(file: &Path) -> bool {
    use std::os::unix::ffi::OsStrExt;
    let Ok(c) = std::ffi::CString::new(file.as_os_str().as_bytes()) else {
        return false;
    };
    // SAFETY: access(2) with a NUL-terminated path; it only reads.
    file.is_file() && unsafe { libc::access(c.as_ptr(), libc::X_OK) == 0 }
}

/// The screen of the version installed in `dir`: web/ beside the Rust one's program, or the TypeScript package's.
pub fn web_in(dir: &Path) -> PathBuf {
    if executable(&binary_in(dir)) {
        dir.join(WEB)
    } else {
        ts_package_in(dir).join(WEB)
    }
}

/// What runs the version installed in `dir`: its gasho-hub if it may be run (as the service's SERVICE_SCRIPT chooses,
/// with `[ -x ]`), else the TypeScript one's cli.js on Node.js; None when it has neither (not a whole install).
pub fn program_in(dir: &Path, node: &str) -> Option<Vec<String>> {
    let binary = binary_in(dir);
    if executable(&binary) {
        return Some(vec![binary.to_string_lossy().into_owned()]);
    }
    let cli = cli_in(dir);
    cli.is_file()
        .then(|| vec![node.to_owned(), cli.to_string_lossy().into_owned()])
}

/// This machine as Node.js names it (`process.platform`-`process.arch`), as a release names its tarballs.
pub fn machine() -> String {
    let platform = match std::env::consts::OS {
        "macos" => "darwin",
        other => other,
    };
    let arch = match std::env::consts::ARCH {
        "x86_64" => "x64",
        "aarch64" => "arm64",
        other => other,
    };
    format!("{platform}-{arch}")
}

/// The layout's versions folder, as configured and as its real path (they differ when a folder above it is a link).
pub fn versions_dirs(layout: &Layout) -> Vec<PathBuf> {
    let mut dirs = vec![layout.versions.clone()];
    if let Ok(real) = std::fs::canonicalize(&layout.versions)
        && real != layout.versions
    {
        dirs.push(real);
    }
    dirs
}

/// How the program at `program` (its real path) was installed: as the gasho-hub of a folder of `versions_dirs`, or
/// else built from a clone (or run from anywhere else, such as where install.sh unpacked it).
pub fn install_of(program: &Path, versions_dirs: &[PathBuf]) -> Install {
    for dir in versions_dirs {
        let Ok(rel) = program.strip_prefix(dir) else { continue };
        let Some(Component::Normal(version)) = rel.components().next() else {
            continue;
        };
        let version = version.to_string_lossy();
        if is_version(&version) && binary_in(&dir.join(&*version)) == program {
            return Install::Managed {
                version: version.into_owned(),
            };
        }
    }
    Install::Repo {
        program: program.to_path_buf(),
    }
}

/// This program's real path (through ~/.local/bin/gasho-hub and `current`).
pub fn this_program() -> PathBuf {
    std::env::current_exe()
        .and_then(std::fs::canonicalize)
        .unwrap_or_default()
}

pub fn this_install(layout: &Layout) -> Install {
    install_of(&this_program(), &versions_dirs(layout))
}

/// Where releases are downloaded from: GASHO_HUB_RELEASES, else gasho.4rtofl.org/hub (the same as latest.rs reads).
pub fn releases_base() -> String {
    match std::env::var(crate::latest::HUB_RELEASES_ENV) {
        Ok(b) if !b.is_empty() => b.trim_end_matches('/').to_owned(),
        _ => crate::latest::DEFAULT_HUB_RELEASES.into(),
    }
}

/// What runs on the Gasho server's machine to install gasho-hub, to switch from the TypeScript one, or to set it up
/// again.
pub fn install_command() -> String {
    format!("curl -fsSL {}/install.sh | sh", releases_base())
}

/// How the service marks the process it starts (the TypeScript launcher's GASHO_HUB_LAUNCHER): with INVOCATION_ID
/// (systemd) or XPC_SERVICE_NAME (launchd), the Gasho server knows that it runs as the service (service.rs).
pub const LAUNCHER_ENV: &str = "GASHO_HUB_LAUNCHER";

/// What the service set up by `gasho-hub install` runs: /bin/sh -c SERVICE_SCRIPT gasho-hub <node> <root> start. It
/// runs current's gasho-hub if it has one, else the TypeScript gasho-hub's launcher (beside `current`, launcher.ts),
/// so that a version that goes back by switching `current` starts as it is, whichever of the two it is. Either finds
/// its layout in GASHO_HUB_HOME and knows it runs as the service by GASHO_HUB_LAUNCHER, as the TypeScript launcher
/// sets them. The values are arguments, never quoted into it.
pub const SERVICE_SCRIPT: &str = r#"n=$1 r=$2; shift 2; export GASHO_HUB_HOME="$r" GASHO_HUB_LAUNCHER=1; [ -x "$r/current/gasho-hub" ] && exec "$r/current/gasho-hub" "$@"; exec "$n" --disable-warning=ExperimentalWarning "$r/launcher.mjs" "$@""#;

/// What the service set up by `gasho-hub install` runs (before "start"), with `node` for a version without gasho-hub
/// (the TypeScript one).
pub fn managed_argv(node: &str, layout: &Layout) -> Vec<String> {
    vec![
        "/bin/sh".into(),
        "-c".into(),
        SERVICE_SCRIPT.into(),
        PROGRAM.into(),
        node.into(),
        layout.root.to_string_lossy().into_owned(),
    ]
}

/// What the service runs (before "start"): the version that `current` links to (SERVICE_SCRIPT), or the program built
/// from a clone.
pub fn service_argv(i: &Install, node: &str, layout: &Layout) -> Vec<String> {
    match i {
        Install::Repo { program } => vec![program.to_string_lossy().into_owned()],
        Install::Managed { .. } => managed_argv(node, layout),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_layout_is_the_typescript_ones_and_a_release_lies_flat_in_its_folder() {
        let l = layout_in(Path::new("/h/.local/share/gasho/hub"));
        assert_eq!(l.current, Path::new("/h/.local/share/gasho/hub/current"));
        assert_eq!(l.launcher, Path::new("/h/.local/share/gasho/hub/launcher.mjs"));
        assert_eq!(l.trial_file, Path::new("/h/.local/share/gasho/hub/trial.json"));
        assert_eq!(l.update_file, Path::new("/h/.local/share/gasho/hub/update.json"));
        assert_eq!(l.rollback_file, Path::new("/h/.local/share/gasho/hub/rollback.json"));
        assert_eq!(
            l.last_error_file,
            Path::new("/h/.local/share/gasho/hub/last-error.json")
        );
        assert_eq!(
            cli_in(&version_dir(&l, "0.28.1")),
            Path::new("/h/.local/share/gasho/hub/versions/0.28.1/node_modules/@4rtofl/gasho-hub/lib/cli.js")
        );
        assert_eq!(
            binary_in(&version_dir(&l, "1.0.0")),
            Path::new("/h/.local/share/gasho/hub/versions/1.0.0/gasho-hub")
        );
    }

    #[test]
    fn this_machine_is_named_as_node_names_it() {
        let m = machine();
        #[cfg(all(target_os = "linux", target_arch = "x86_64"))]
        assert_eq!(m, "linux-x64");
        #[cfg(all(target_os = "macos", target_arch = "aarch64"))]
        assert_eq!(m, "darwin-arm64");
        assert!(!m.is_empty());
    }

    #[test]
    fn how_it_was_installed_from_where_it_runs() {
        let l = layout_in(Path::new("/h/d"));
        let dirs = vec![l.versions.clone(), PathBuf::from("/real/d/versions")];
        assert_eq!(
            install_of(&binary_in(&version_dir(&l, "1.0.0")), &dirs),
            Install::Managed {
                version: "1.0.0".into()
            }
        );
        assert_eq!(
            install_of(Path::new("/real/d/versions/1.0.1/gasho-hub"), &dirs),
            Install::Managed {
                version: "1.0.1".into()
            }
        );
        for other in [
            version_dir(&l, "1.0.0").join("web/gasho-hub"),
            l.versions.join(".1.0.0-12-abc/gasho-hub"),
            PathBuf::from("/tmp/gasho-hub.XXXX/gasho-hub"),
            PathBuf::from("/src/Gasho.Hub/target/release/gasho-hub"),
        ] {
            assert!(matches!(install_of(&other, &dirs), Install::Repo { .. }), "{other:?}");
        }
    }

    #[test]
    fn the_script_runs_current_s_gasho_hub_else_the_typescript_launcher() {
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path().join("hub");
        let layout = layout_in(&root);
        std::fs::create_dir_all(version_dir(&layout, "1.0.0")).unwrap();
        std::os::unix::fs::symlink("versions/1.0.0", &layout.current).unwrap();
        let node = dir.path().join("node");
        std::fs::write(
            &node,
            "#!/bin/sh\necho node \"$@\" \"$GASHO_HUB_HOME\" \"$GASHO_HUB_LAUNCHER\"\n",
        )
        .unwrap();
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&node, std::fs::Permissions::from_mode(0o755)).unwrap();
        let run = || {
            let argv = managed_argv(&node.to_string_lossy(), &layout);
            let out = std::process::Command::new(&argv[0])
                .args(&argv[1..])
                .arg("start")
                .output()
                .unwrap();
            String::from_utf8(out.stdout).unwrap()
        };
        let r = root.display();
        assert_eq!(
            run(),
            format!("node --disable-warning=ExperimentalWarning {r}/launcher.mjs start {r} 1\n")
        );
        let binary = binary_in(&version_dir(&layout, "1.0.0"));
        std::fs::write(
            &binary,
            "#!/bin/sh\necho binary \"$@\" \"$GASHO_HUB_HOME\" \"$GASHO_HUB_LAUNCHER\"\n",
        )
        .unwrap();
        // Not runnable: still the launcher.
        assert!(run().starts_with("node "));
        std::fs::set_permissions(&binary, std::fs::Permissions::from_mode(0o755)).unwrap();
        assert_eq!(run(), format!("binary start {r} 1\n"));
        assert_eq!(
            service_argv(
                &Install::Repo {
                    program: "/src/target/release/gasho-hub".into()
                },
                "node",
                &layout
            ),
            vec!["/src/target/release/gasho-hub"]
        );
    }

    #[test]
    fn releases_come_from_gasho_4rtofl_org_unless_told_otherwise() {
        if std::env::var_os(crate::latest::HUB_RELEASES_ENV).is_none() {
            assert_eq!(releases_base(), "https://gasho.4rtofl.org/hub");
            assert_eq!(
                install_command(),
                "curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh"
            );
        }
    }
}
