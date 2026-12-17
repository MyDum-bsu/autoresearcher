fn main() {
    // Custom commands need an app ACL too, including for a Local webview.
    let commands = &[
        "get_server",
        "configure_server",
        "get_snapshot",
        "load_graph",
        "read_tail",
        "open_explorer_window",
        "start_stream",
    ];
    tauri_build::try_build(
        tauri_build::Attributes::new()
            .app_manifest(tauri_build::AppManifest::new().commands(commands)),
    )
    .expect("build the Observer command allowlist");
}
