//! Configuration checks complement the real WebKitGTK ACL probes. In
//! particular, a permission granted only to a different command may elude
//! a negative test that invokes get_server.
use serde_json::{Value, json};

#[test]
fn only_bundled_main_can_use_ipc() {
    let config: Value = serde_json::from_str(include_str!("../tauri.conf.json")).unwrap();
    let acl: Value = serde_json::from_str(include_str!("../capabilities/default.json")).unwrap();
    let app = &config["app"];
    assert_eq!(app["security"]["capabilities"], json!(["default"]));
    assert_eq!(app["windows"].as_array().unwrap().len(), 1);
    assert_eq!(app["windows"][0]["label"], "main");
    assert_eq!(app["windows"][0]["decorations"], false);
    assert_eq!(app["windows"][0]["devtools"], false);
    assert_eq!(
        app["security"]["csp"],
        "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-src 'none'; object-src 'none'; base-uri 'none'"
    );
    assert_eq!(acl["identifier"], "default");
    assert_eq!(acl["windows"], json!(["main"]));
    assert_eq!(acl["local"], true);
    assert!(acl.get("webviews").is_none());
    assert!(acl.get("remote").is_none());
    let allowed = [
        "allow-get-server",
        "allow-configure-server",
        "allow-get-snapshot",
        "allow-load-graph",
        "allow-read-tail",
        "allow-open-explorer-window",
        "allow-start-stream",
        "core:event:allow-listen",
        "core:event:allow-unlisten",
        "core:window:allow-is-maximized",
        "core:window:allow-start-dragging",
        "core:window:allow-start-resize-dragging",
        "core:window:allow-toggle-maximize",
        "core:window:allow-minimize",
        "core:window:allow-close",
    ];
    let permissions = acl["permissions"].as_array().unwrap();
    assert_eq!(allowed.len(), permissions.len());
    for name in allowed {
        assert!(permissions.iter().any(|item| item == name), "{name}");
    }
}
