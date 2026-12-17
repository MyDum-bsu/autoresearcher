//! Linux-only integration probe. Built exclusively by cargo test with
//! native-probe. The production desktop has no test command or test endpoint.
use super::*;
use std::{
    sync::{
        Arc,
        atomic::{AtomicUsize, Ordering::SeqCst},
    },
    time::Duration,
};
use tauri::{
    Url, WebviewWindow,
    ipc::{CallbackFn, InvokeResponse},
    webview::InvokeRequest,
};
use tokio::{
    sync::oneshot,
    time::{sleep, timeout},
};

pub static COMMANDS: AtomicUsize = AtomicUsize::new(0);

async fn js(view: &WebviewWindow, code: &str) -> Result<Value> {
    let (tx, mut rx) = tokio::sync::mpsc::channel(1);
    view.eval_with_callback(code, move |json| {
        let _ = tx.try_send(json);
    })
    .map_err(|_| "WebKit evaluation failed")?;
    let json = timeout(Duration::from_secs(4), rx.recv())
        .await
        .map_err(|_| "WebKit callback timed out")?
        .ok_or("WebKit callback lost")?;
    Ok(serde_json::from_str(&json).unwrap_or(Value::Null))
}

async fn wait_for(view: &WebviewWindow, condition: &str) -> Result<()> {
    for _ in 0..100 {
        // On Linux Wry queues scripts before the first load and omits the
        // callback. Retry only read-only predicates during that startup gap.
        match js(view, condition).await {
            Ok(Value::Bool(true)) => return Ok(()),
            Ok(_) | Err("WebKit callback lost") => (),
            Err(e) => return Err(e),
        }
        sleep(Duration::from_millis(100)).await;
    }
    eprintln!("WebKit did not reach expected state: {condition}");
    let diagnostic = js(view, "({state: document.readyState, bridge: typeof window.__TAURI_INTERNALS__?.invoke, post: typeof window.__TAURI_INTERNALS__?.postMessage, nodes: document.querySelectorAll('.node').length, status: document.querySelector('.connection')?.innerText, heading: document.querySelector('h2')?.innerText, probe: window.probe})").await?;
    eprintln!("WebKit state {diagnostic}");
    Err("WebKit state timed out")
}

// Use real Tauri dispatch with a valid invoke key. Vary one dimension at a
// time so a missing key or unregistered command cannot produce a false pass.
async fn dispatch(view: &WebviewWindow, url: Url, allow: bool) -> Result<()> {
    let (tx, rx) = oneshot::channel();
    let request = InvokeRequest {
        cmd: "get_server".into(),
        callback: CallbackFn(712),
        error: CallbackFn(713),
        url,
        body: serde_json::json!({}).into(),
        headers: Default::default(),
        invoke_key: view.app_handle().invoke_key().to_owned(),
    };
    view.clone().on_message(
        request,
        Box::new(move |_, name, response, _, _| {
            let ok = match response {
                InvokeResponse::Ok(_) => allow,
                InvokeResponse::Err(e) => {
                    !allow && e.0.as_str().is_some_and(|s| s.contains("not allowed"))
                }
            };
            let _ = tx.send(ok && name == "get_server");
        }),
    );
    match timeout(Duration::from_secs(3), rx).await {
        Ok(Ok(true)) => Ok(()),
        _ => Err("unexpected ACL result from real Tauri dispatcher"),
    }
}

const PROBE: &str = r#"<!doctype html>
<meta charset="utf-8">
<title>Isolation probe</title>
<button id="node">Explorer node</button>
<script>
  const result = window.probe = {clicked:false, normal:'pending', raw:'pending', blocked:0, failures:0}
  document.getElementById('node').onclick = () => {result.clicked=true}
  document.getElementById('node').click()
  addEventListener('securitypolicyviolation', e => {
    if (e.effectiveDirective === 'connect-src' || e.violatedDirective.startsWith('connect-src')) result.blocked++
  })
  for (const url of [new URL('/blocked', location.href).href, 'https://observer-probe.invalid/blocked']) {
    fetch(url).then(() => result.egress=true).catch(() => result.failures++)
  }
  const rejected = e => String(e).includes('not allowed') ? 'acl' : 'other'
  const api = window.__TAURI_INTERNALS__
  window.__TAURI_INTERNALS__?.invoke('get_server').then(() => result.normal='allowed', e => result.normal=rejected(e))
  const callback = api?.transformCallback(() => result.raw='allowed',true)
  const error = api?.transformCallback(e => result.raw=rejected(e),true)
  window.webkit?.messageHandlers?.ipc?.postMessage(JSON.stringify({
    cmd:'get_server',callback,error,payload:{},options:{customProtocolIpcBlocked:true},__TAURI_INVOKE_KEY__:PROBE_KEY
  }))
</script>"#;

async fn exercise(app: AppHandle, requests: Arc<AtomicUsize>) -> Result<()> {
    let main = app.get_webview_window("main").ok_or("no main view")?;
    wait_for(&main,"document.querySelectorAll('.node').length === 8 && document.querySelector('.connection')?.innerText.includes('Connected')").await?;
    if js(&main,"document.querySelectorAll('iframe').length === 0 && document.querySelectorAll('.edge').length === 8 && document.querySelectorAll('.window-actions button').length === 3 && document.documentElement.scrollWidth <= innerWidth").await?!=true {
        return Err("invalid privileged DOM or window controls");
    }
    let local = main.url().map_err(|_| "missing main URL")?;
    if !matches!(local.scheme(), "tauri" | "http") {
        return Err("main assets not local");
    }
    println!(
        "Bundled main loaded real snapshot, SSE and graph. Frameless controls present. Scale factor {}",
        main.scale_factor().unwrap_or(0.)
    );
    dispatch(&main, local.clone(), true).await?;
    wait_for(
        &main,
        "document.querySelector('.events')?.textContent.includes('audit_stream_check')",
    )
    .await?;
    if COMMANDS.swap(0, SeqCst) != 1 {
        return Err("positive control did not reach the registered command exactly once");
    }
    js(
        &main,
        "document.querySelector('.proof-controls button.primary').click(); true",
    )
    .await?;
    let viewer = loop {
        if let Some(window) = app.get_webview_window(viewer::LABEL) {
            break window;
        }
        sleep(Duration::from_millis(80)).await;
    };
    wait_for(
        &viewer,
        "!!document.querySelector('[data-pick-node=\"convex_sq_gap\"]')",
    )
    .await?;
    if js(&viewer,r#"(() => {const button=document.querySelector('[data-pick-node="convex_sq_gap"]');button.click();return button.classList.contains('is-active')})()"#).await?!=true {
        return Err("real archived Explorer click failed");
    }
    let first = viewer.url().map_err(|_| "missing viewer URL")?;
    if first.scheme() != "http"
        || first.host_str() != Some("127.0.0.1")
        || !first.path().starts_with("/e/")
    {
        return Err("viewer did not have a loopback top-level URL");
    }
    println!("Real archived Explorer fetched and digest checked. Inline JS click succeeded.");
    let obs = app.state::<Observer>();
    let before = requests.load(SeqCst);
    // Only a locally constructed test fixture receives the valid IPC key.
    // No operator credential is ever interpolated into a WebView.
    let key = serde_json::to_string(app.invoke_key()).map_err(|_| "probe key")?;
    obs.viewer
        .open(&app, PROBE.replace("PROBE_KEY", &key).into_bytes())
        .await?;
    wait_for(&viewer,"!!window.probe && window.probe.failures === 2 && window.probe.normal !== 'pending' && window.probe.raw !== 'pending'").await?;
    let external = viewer.url().map_err(|_| "missing probe URL")?;
    if external == first || external.origin() != first.origin() || app.webview_windows().len() != 2
    {
        return Err("viewer token did not rotate or window was duplicated");
    }
    dispatch(&viewer, local, false).await?;
    dispatch(&main, external.clone(), false).await?;
    dispatch(&viewer, external, false).await?;
    sleep(Duration::from_millis(300)).await;
    let result = js(&viewer, "window.probe").await?;
    println!(
        "IPC probe {result}. Rust calls after positive control: {}",
        COMMANDS.load(SeqCst)
    );
    if result["clicked"] != true
        || result["normal"] != "acl"
        || result["raw"] != "acl"
        || result["failures"] != 2
        || result["blocked"] != 2
        || result.get("egress").is_some()
        || COMMANDS.load(SeqCst) != 0
        || requests.load(SeqCst) != before + 1
    {
        return Err("inline interaction, IPC or network isolation regression");
    }
    println!(
        "PASS main/local allowed, viewer/local denied, main/external denied, viewer/external denied. Both JS paths denied with the real key. No network egress."
    );
    Ok(())
}

#[test]
fn webkit_isolation() {
    let dir = std::path::PathBuf::from(
        std::env::var_os("OBSERVER_PROBE_CONFIG").expect("launch with node audit/native.mjs"),
    );
    let mut remote = Remote::with_config(&dir).unwrap();
    remote.base = remote::validate_server(
        &std::env::var("OBSERVER_PROBE_URL").expect("launch with node audit/native.mjs"),
    )
    .unwrap();
    assert!(remote.base.starts_with("http://127.0.0.1:"));
    if let Ok(port) = std::env::var("OBSERVER_PROBE_TLS_PORT") {
        tauri::async_runtime::block_on(
            remote.probe_tls(port.parse().unwrap(), &dir.join("ca.pem")),
        );
    }
    let viewer = tauri::async_runtime::block_on(Viewer::start()).unwrap();
    let requests = viewer.requests.clone();
    let (tx, rx) = std::sync::mpsc::channel();
    let app = builder(remote, viewer)
        .any_thread()
        .build(tauri::generate_context!())
        .unwrap();
    app.run_return(move |handle, event| {
        if let tauri::RunEvent::Ready = event {
            let handle = handle.clone();
            let tx = tx.clone();
            let requests = requests.clone();
            tauri::async_runtime::spawn(async move {
                let result =
                    timeout(Duration::from_secs(45), exercise(handle.clone(), requests)).await;
                let _ = tx.send(result.unwrap_or(Err("isolation probe timeout")));
                handle.exit(0);
            });
        }
    });
    rx.recv_timeout(Duration::from_secs(2)).unwrap().unwrap();
}
