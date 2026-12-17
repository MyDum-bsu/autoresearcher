mod chrome;
mod remote;
mod viewer;

use remote::{Remote, Result};
use serde_json::Value;
use std::sync::Mutex;
use tauri::{AppHandle, Manager, State};
use viewer::Viewer;

fn hex(bytes: &[u8]) -> String {
    use std::fmt::Write;
    let mut encoded = String::with_capacity(2 * bytes.len());
    for byte in bytes {
        write!(&mut encoded, "{byte:02x}").expect("string formatting");
    }
    encoded
}

struct Session {
    remote: Remote,
    stream: Option<tauri::async_runtime::JoinHandle<()>>,
}

struct Observer {
    session: Mutex<Session>,
    viewer: Viewer,
    opening: tokio::sync::Mutex<()>,
}

impl Observer {
    fn remote(&self) -> Result<Remote> {
        Ok(self
            .session
            .lock()
            .map_err(|_| "Session unavailable")?
            .remote
            .clone())
    }
}

#[tauri::command]
fn get_server(state: State<'_, Observer>) -> Result<String> {
    #[cfg(all(test, feature = "native-probe"))]
    native_probe::COMMANDS.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
    Ok(state.remote()?.base)
}

#[tauri::command]
fn configure_server(url: String, state: State<'_, Observer>) -> Result<String> {
    let base = remote::validate_server(&url)?;
    let mut session = state.session.lock().map_err(|_| "Session unavailable")?;
    if let Some(task) = session.stream.take() {
        task.abort();
    }
    session.remote.base.clone_from(&base);
    Ok(base)
}

#[tauri::command]
async fn get_snapshot(state: State<'_, Observer>) -> Result<Value> {
    state.remote()?.json("/api/snapshot").await
}

#[tauri::command]
async fn load_graph(opaque_id: String, state: State<'_, Observer>) -> Result<Value> {
    remote::validate_id(&opaque_id)?;
    state
        .remote()?
        .json(&format!("/api/archives/{opaque_id}/graph"))
        .await
}

#[tauri::command]
async fn read_tail(address: String, state: State<'_, Observer>) -> Result<Value> {
    if !(2..=64).contains(&address.len())
        || !address.starts_with('t')
        || !address.bytes().all(|b| b.is_ascii_alphanumeric())
    {
        return Err("Invalid terminal address");
    }
    state
        .remote()?
        .json(&format!("/api/herdr/{address}/tail"))
        .await
}

#[tauri::command]
async fn open_explorer_window(
    opaque_id: String,
    app: AppHandle,
    state: State<'_, Observer>,
) -> Result<()> {
    remote::validate_id(&opaque_id)?;
    let _guard = state.opening.lock().await;
    let html = state.remote()?.verified_html(&opaque_id).await?;
    state.viewer.open(&app, html).await
}

#[tauri::command]
fn start_stream(app: AppHandle, state: State<'_, Observer>) -> Result<()> {
    let mut session = state.session.lock().map_err(|_| "Session unavailable")?;
    if let Some(task) = session.stream.take() {
        task.abort();
    }
    let remote = session.remote.clone();
    session.stream = Some(tauri::async_runtime::spawn(remote.stream(app)));
    Ok(())
}

fn builder(remote: Remote, viewer: Viewer) -> tauri::Builder<tauri::Wry> {
    tauri::Builder::default()
        .manage(Observer {
            session: Mutex::new(Session {
                remote,
                stream: None,
            }),
            viewer,
            opening: tokio::sync::Mutex::new(()),
        })
        .invoke_system(include_str!("ipc.js"))
        .invoke_handler(tauri::generate_handler![
            get_server,
            configure_server,
            get_snapshot,
            load_graph,
            read_tail,
            open_explorer_window,
            start_stream,
        ])
        .on_window_event(|window, event| {
            if let tauri::WindowEvent::Destroyed = event {
                if window.label() == viewer::LABEL {
                    window.state::<Observer>().viewer.clear();
                } else if window.label() == "main" {
                    window.app_handle().exit(0);
                }
            }
        })
}

fn main() {
    let remote = Remote::new().expect("initialize system TLS");
    let viewer =
        tauri::async_runtime::block_on(Viewer::start()).expect("bind the local Explorer viewer");
    builder(remote, viewer)
        .run(tauri::generate_context!())
        .expect("run the proof observer");
}

#[cfg(all(test, feature = "native-probe"))]
mod native_probe;
