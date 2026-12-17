use crate::{
    chrome,
    remote::{MAX_DOCUMENT, Result},
};
use axum::{
    Router,
    body::Bytes,
    extract::{Request, State},
    http::{Method, StatusCode, header},
    response::{IntoResponse, Response},
};
use std::{
    net::SocketAddr,
    sync::{Arc, Mutex},
};
use tauri::{
    AppHandle, Manager, Url, WebviewUrl, WebviewWindowBuilder, webview::NewWindowResponse,
};
use tokio::net::TcpListener;

pub const LABEL: &str = "explorer-viewer";
const CSP: &str = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; connect-src 'none'; form-action 'none'";
const UNAVAILABLE: &str = "Explorer viewer unavailable";

// A one-entry, in-memory map. Each replacement revokes the previous URL.
#[derive(Clone)]
pub struct Viewer {
    address: SocketAddr,
    slot: Arc<Mutex<Option<(String, Bytes)>>>,
    #[cfg(test)]
    pub requests: Arc<std::sync::atomic::AtomicUsize>,
}

impl Viewer {
    pub async fn start() -> std::io::Result<Self> {
        let listener = TcpListener::bind("127.0.0.1:0").await?;
        let viewer = Self {
            address: listener.local_addr()?,
            slot: Default::default(),
            #[cfg(test)]
            requests: Default::default(),
        };
        let router = Router::new().fallback(serve).with_state(viewer.clone());
        tokio::spawn(async move {
            let _ = axum::serve(listener, router).await;
        });
        Ok(viewer)
    }

    fn install(&self, html: Vec<u8>) -> Result<Url> {
        if html.is_empty() || html.len() > MAX_DOCUMENT {
            return Err(UNAVAILABLE);
        }
        let mut random = [0u8; 32];
        getrandom::fill(&mut random).map_err(|_| UNAVAILABLE)?;
        let path = format!("/e/{}", crate::hex(&random));
        let url = Url::parse(&format!("http://{}{path}", self.address)).map_err(|_| UNAVAILABLE)?;
        *self.slot.lock().map_err(|_| UNAVAILABLE)? = Some((path, Bytes::from(html)));
        Ok(url)
    }

    pub fn clear(&self) {
        if let Ok(mut slot) = self.slot.lock() {
            *slot = None;
        }
    }

    fn allows(&self, url: &Url) -> bool {
        url.scheme() == "http"
            && url.host_str() == Some("127.0.0.1")
            && url.port() == Some(self.address.port())
            && url.username().is_empty()
            && url.password().is_none()
            && url.query().is_none()
            // Explorer theorem tabs change only the fragment, never the HTTP path.
            && self
                .slot
                .lock()
                .is_ok_and(|slot| slot.as_ref().is_some_and(|(p, _)| p == url.path()))
    }

    pub async fn open(&self, app: &AppHandle, html: Vec<u8>) -> Result<()> {
        let url = self.install(html)?;
        if let Some(win) = app.get_webview_window(LABEL) {
            win.navigate(url).map_err(|_| UNAVAILABLE)?;
            win.unminimize().map_err(|_| UNAVAILABLE)?;
            win.set_focus().map_err(|_| UNAVAILABLE)?;
            return Ok(());
        }
        let viewer = self.clone();
        // Never use an application protocol, main-frame iframe, or a remote
        // capability. Wry must see the external URL as the top-level URI.
        let builder = WebviewWindowBuilder::new(app, LABEL, WebviewUrl::External(url))
            .title("Proof Explorer")
            .inner_size(1160., 820.)
            .min_inner_size(520., 380.)
            .decorations(false)
            .resizable(true)
            .visible(false)
            .disable_drag_drop_handler()
            .devtools(false)
            .incognito(true)
            .on_navigation(move |next| viewer.allows(next))
            .on_new_window(|_, _| NewWindowResponse::Deny)
            .on_download(|_, _| false);
        let win = builder.build().map_err(|_| UNAVAILABLE)?;
        let (tx, rx) = tokio::sync::oneshot::channel();
        app.run_on_main_thread(move || {
            let result = chrome::attach(&win).and_then(|()| win.show());
            if result.is_err() {
                let _ = win.destroy();
            }
            let _ = tx.send(result.is_ok());
        })
        .map_err(|_| UNAVAILABLE)?;
        if rx.await.unwrap_or(false) {
            Ok(())
        } else {
            Err(UNAVAILABLE)
        }
    }
}

async fn serve(State(viewer): State<Viewer>, req: Request) -> Response {
    #[cfg(test)]
    viewer
        .requests
        .fetch_add(1, std::sync::atomic::Ordering::SeqCst);
    let missing = || StatusCode::NOT_FOUND.into_response();
    if req.method() != Method::GET
        || req.uri().query().is_some()
        || req.uri().authority().is_some()
        || req
            .headers()
            .get(header::HOST)
            .and_then(|h| h.to_str().ok())
            != Some(&viewer.address.to_string())
    {
        return missing();
    }
    let Ok(slot) = viewer.slot.lock() else {
        return missing();
    };
    let Some((path, bytes)) = slot.as_ref() else {
        return missing();
    };
    if req.uri().path() != path {
        return missing();
    }
    (
        [
            (header::CONTENT_TYPE, "text/html; charset=utf-8"),
            (header::CONTENT_SECURITY_POLICY, CSP),
            (header::REFERRER_POLICY, "no-referrer"),
            (header::CACHE_CONTROL, "no-store"),
            (header::X_CONTENT_TYPE_OPTIONS, "nosniff"),
        ],
        bytes.clone(),
    )
        .into_response()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn only_current_document_and_its_theorem_fragments() {
        let viewer = Viewer::start().await.unwrap();
        assert!(viewer.install(Vec::new()).is_err());
        assert!(viewer.install(vec![0; (8 << 20) + 1]).is_err());
        let url = viewer.install(b"tabs".to_vec()).unwrap();
        let section = url.join("#section").unwrap();
        assert!(viewer.allows(&section));
        for other in [
            url.join("?query#section").unwrap(),
            url.join("/e/other#section").unwrap(),
            Url::parse(&format!("http://user@{}{}", viewer.address, url.path())).unwrap(),
            Url::parse(&format!("http://:pass@{}{}", viewer.address, url.path())).unwrap(),
            Url::parse(&format!(
                "http://localhost:{}{}",
                viewer.address.port(),
                url.path()
            ))
            .unwrap(),
            Url::parse(&format!("http://127.0.0.1:0{}", url.path())).unwrap(),
            Url::parse(&format!("https://{}{}", viewer.address, url.path())).unwrap(),
        ] {
            assert!(!viewer.allows(&other));
        }
        viewer.clear();
        assert!(!viewer.allows(&section));
    }

    #[tokio::test]
    async fn loopback_single_slot_and_exact_method_path() {
        let server = Viewer::start().await.unwrap();
        let first = server.install(b"first".to_vec()).unwrap();
        let url = server.install(b"second".to_vec()).unwrap();
        assert!(server.address.ip().is_loopback());
        assert_eq!(url.path().len(), 3 + 64);
        assert!(!server.allows(&first));
        assert!(server.allows(&url));
        let http = reqwest::Client::builder().no_proxy().build().unwrap();
        let response = http.get(url.clone()).send().await.unwrap();
        assert_eq!(response.status(), 200);
        assert_eq!(
            response.headers()[header::CONTENT_SECURITY_POLICY],
            "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; connect-src 'none'; form-action 'none'"
        );
        assert_eq!(
            response.headers()[header::CONTENT_TYPE],
            "text/html; charset=utf-8"
        );
        assert_eq!(response.text().await.unwrap(), "second");
        for req in [
            http.head(url.clone()),
            http.post(url.clone()),
            http.get(first),
            http.get(url.join("/").unwrap()),
            http.get(url.join("?extra").unwrap()),
            http.get(url.clone()).header("Host", "other.invalid"),
        ] {
            assert_eq!(req.send().await.unwrap().status(), 404);
        }
        server.clear();
        assert_eq!(http.get(url).send().await.unwrap().status(), 404);
    }
}
