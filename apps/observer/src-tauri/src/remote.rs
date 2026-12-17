use reqwest::{Client, RequestBuilder, Response, StatusCode, redirect::Policy};
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use std::{
    fs::OpenOptions,
    io::{ErrorKind, Read},
    os::unix::fs::{MetadataExt, OpenOptionsExt},
    path::{Path, PathBuf},
    time::Duration,
};
use tauri::{AppHandle, Emitter};

pub type Result<T> = std::result::Result<T, &'static str>;
pub const MAX_DOCUMENT: usize = 8 << 20;
const DEFAULT: &str = "https://observer.tailnet.ts.net:8447";
const INVALID: &str = "Invalid Observer address";
const AUTH: &str = "Private owner credential unavailable";
const IO: &str = "Observer unavailable";
const INTEGRITY: &str = "Explorer integrity check failed";

// Check raw authority spelling before URL parsing. In particular, do not
// accept URL parser normalizations such as 127.1, userinfo or dot segments.
pub fn validate_server(input: &str) -> Result<String> {
    let base = input.strip_suffix('/').unwrap_or(input);
    let (scheme, authority) = base.split_once("://").ok_or(INVALID)?;
    let (host, port) = authority.rsplit_once(':').ok_or(INVALID)?;
    if !port.bytes().all(|b| b.is_ascii_digit()) || port.parse::<u16>().unwrap_or(0) == 0 {
        return Err(INVALID);
    }
    let tailnet = host.strip_suffix(".ts.net").is_some_and(|prefix| {
        host.len() <= 253
            && prefix.split('.').all(|label| {
                (1..=63).contains(&label.len())
                    && !label.starts_with('-')
                    && !label.ends_with('-')
                    && label
                        .bytes()
                        .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-')
            })
    });
    if !((scheme == "https" && tailnet) || (scheme == "http" && host == "127.0.0.1")) {
        return Err(INVALID);
    }
    let parsed = tauri::Url::parse(base).map_err(|_| INVALID)?;
    if parsed.host_str() != Some(host)
        || parsed.path() != "/"
        || parsed.query().is_some()
        || parsed.fragment().is_some()
    {
        return Err(INVALID);
    }
    Ok(base.to_string())
}

pub fn validate_id(id: &str) -> Result<()> {
    if (8..=64).contains(&id.len())
        && id
            .bytes()
            .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || matches!(b, b'_' | b'-'))
    {
        Ok(())
    } else {
        Err("Invalid archive identifier")
    }
}

fn private_setting(file: &Path) -> Result<Option<String>> {
    let f = match OpenOptions::new()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(file)
    {
        Ok(f) => f,
        Err(e) if e.kind() == ErrorKind::NotFound => return Ok(None),
        Err(_) => return Err(AUTH),
    };
    let meta = f.metadata().map_err(|_| AUTH)?;
    // SAFETY: geteuid has no parameters or preconditions.
    if !meta.is_file()
        || meta.mode() & 0o7777 != 0o600
        || meta.uid() != unsafe { libc::geteuid() }
        || meta.len() > 4096
    {
        return Err(AUTH);
    }
    let mut s = String::new();
    f.take(4097).read_to_string(&mut s).map_err(|_| AUTH)?;
    if s.len() > 4096 {
        return Err(AUTH);
    }
    if s.ends_with('\n') {
        s.pop();
    }
    if s.ends_with('\r') {
        s.pop();
    }
    if s.is_empty() || !s.bytes().all(|b| b.is_ascii_graphic()) {
        return Err(AUTH);
    }
    Ok(Some(s))
}

#[derive(Clone)]
pub struct Remote {
    pub base: String,
    client: Client,
    credential: PathBuf,
}

impl Remote {
    pub fn new() -> Result<Self> {
        let home = std::env::home_dir().ok_or(AUTH)?;
        Self::with_config(&home.join(".config/autoresearcher"))
    }

    fn client_builder() -> reqwest::ClientBuilder {
        // reqwest's rustls platform verifier uses system trust and hostname
        // validation. Redirects and proxy inheritance cannot reroute a bearer.
        Client::builder()
            .tls_backend_rustls()
            .connect_timeout(Duration::from_secs(6))
            .read_timeout(Duration::from_secs(30))
            .redirect(Policy::none())
            .no_proxy()
    }

    pub(crate) fn with_config(dir: &Path) -> Result<Self> {
        let origin = private_setting(&dir.join("observer.url"))?;
        let client = Self::client_builder().build().map_err(|_| IO)?;
        Ok(Self {
            base: validate_server(origin.as_deref().unwrap_or(DEFAULT))?,
            client,
            credential: dir.join("observer.token"),
        })
    }

    // Test-only DNS mappings keep the complete TLS exchange on this machine.
    // The positive control adds the temporary CA to this test client alone.
    #[cfg(test)]
    pub async fn probe_tls(&mut self, port: u16, ca: &Path) {
        const NAME: &str = "probe.observer-test.ts.net";
        const WRONG: &str = "wrong.observer-test.ts.net";
        let addr = std::net::SocketAddr::from(([127, 0, 0, 1], port));
        let builder = || {
            Self::client_builder()
                .resolve(NAME, addr)
                .resolve(WRONG, addr)
        };
        let root = reqwest::Certificate::from_pem(&std::fs::read(ca).unwrap()).unwrap();
        let origin = |name: &str| validate_server(&format!("https://{name}:{port}")).unwrap();
        self.base = origin(NAME);
        self.client = builder().build().unwrap();
        self.expect_certificate_failure().await;
        self.client = builder().tls_certs_merge([root]).build().unwrap();
        self.base = origin(WRONG);
        self.expect_certificate_failure().await;
        self.base = origin(NAME);
        assert!(self.json("/api/snapshot").await.unwrap()["server_epoch"].is_string());
        println!(
            "PASS local HTTPS rejected untrusted CA and wrong hostname, then accepted the matching test certificate"
        );
    }

    #[cfg(test)]
    async fn expect_certificate_failure(&self) {
        use std::error::Error;
        let err = self.get("/api/snapshot").unwrap().send().await.unwrap_err();
        assert!(err.is_connect());
        let mut source = err.source();
        while let Some(cause) = source {
            if cause.to_string().to_lowercase().contains("certificate") {
                return;
            }
            source = cause.source();
        }
        panic!("expected a TLS certificate rejection");
    }

    fn get(&self, path: &str) -> Result<RequestBuilder> {
        let req = self.client.get(format!("{}{path}", self.base));
        match private_setting(&self.credential)? {
            Some(token) => Ok(req.bearer_auth(token)),
            // Tailscale Serve identifies the owner on its Unix socket.
            None if self.base.starts_with("https://") => Ok(req),
            None => Err(AUTH),
        }
    }

    async fn bytes(&self, path: &str, limit: usize) -> Result<Vec<u8>> {
        let mut r = self
            .get(path)?
            .timeout(Duration::from_secs(15))
            .send()
            .await
            .map_err(|_| IO)?;
        if r.status() != StatusCode::OK
            || r.content_length().is_some_and(|size| size > limit as u64)
        {
            return Err(IO);
        }
        let mut bytes = Vec::new();
        while let Some(part) = r.chunk().await.map_err(|_| IO)? {
            if bytes.len() + part.len() > limit {
                return Err(IO);
            }
            bytes.extend_from_slice(&part);
        }
        Ok(bytes)
    }

    pub async fn json(&self, path: &str) -> Result<Value> {
        serde_json::from_slice(&self.bytes(path, MAX_DOCUMENT).await?).map_err(|_| IO)
    }

    pub async fn verified_html(&self, id: &str) -> Result<Vec<u8>> {
        validate_id(id)?;
        let raw = self
            .bytes(&format!("/api/archives/{id}/manifest"), 4096)
            .await?;
        let manifest: Value = serde_json::from_slice(&raw).map_err(|_| INTEGRITY)?;
        if manifest["opaque_id"].as_str() != Some(id) {
            return Err(INTEGRITY);
        }
        let html = self
            .bytes(&format!("/explorers/{id}/index.html"), MAX_DOCUMENT)
            .await?;
        let digest = crate::hex(&Sha256::digest(&html));
        if html.is_empty() || manifest["sha256"].as_str() != Some(&digest) {
            return Err(INTEGRITY);
        }
        Ok(html)
    }

    async fn connect(&self, last: &str) -> Result<Response> {
        let mut req = self
            .get("/api/events")?
            .header("Accept", "text/event-stream");
        if !last.is_empty() {
            req = req.header("Last-Event-ID", last);
        }
        let r = req.send().await.map_err(|_| IO)?;
        if r.status() != StatusCode::OK
            || !r
                .headers()
                .get("content-type")
                .and_then(|h| h.to_str().ok())
                .is_some_and(|h| h.starts_with("text/event-stream"))
        {
            return Err(IO);
        }
        Ok(r)
    }

    pub async fn stream(self, app: AppHandle) {
        let emit = |msg: Value| app.emit_to("main", "observer-stream", msg).map_err(|_| IO);
        let mut last = String::new();
        loop {
            if let Ok(mut response) = self.connect(&last).await {
                if emit(json!({"kind":"connected"})).is_err() {
                    return;
                }
                let mut decoder = Decoder::default();
                while let Ok(Some(chunk)) = response.chunk().await {
                    if decoder.push(&chunk, &mut last, emit).is_err() {
                        break;
                    }
                }
            }
            if emit(json!({"kind":"reconnecting"})).is_err() {
                return;
            }
            tokio::time::sleep(Duration::from_millis(1500)).await;
        }
    }
}

// SSE records span arbitrary reads, including split UTF-8 and CRLF sequences.
// Advance the reconnect cursor only after delivering a complete JSON record.
#[derive(Default)]
struct Decoder {
    bytes: Vec<u8>,
}

impl Decoder {
    fn push(
        &mut self,
        chunk: &[u8],
        last: &mut String,
        emit: impl Fn(Value) -> Result<()>,
    ) -> Result<()> {
        for &b in chunk {
            if b == b'\r' {
                continue;
            }
            if self.bytes.len() >= MAX_DOCUMENT {
                return Err(IO);
            }
            self.bytes.push(b);
            if !self.bytes.ends_with(b"\n\n") {
                continue;
            }
            let record = std::str::from_utf8(&self.bytes).map_err(|_| IO)?;
            let mut id = "";
            let mut kind = "";
            let mut data = Vec::new();
            for line in record.lines() {
                let Some((field, value)) = line.split_once(':') else {
                    continue;
                };
                let value = value.strip_prefix(' ').unwrap_or(value);
                match field {
                    "id" => id = value,
                    "event" => kind = value,
                    "data" => data.push(value),
                    _ => {}
                }
            }
            if matches!(kind, "resnapshot" | "update") {
                if id.len() > 128
                    || !id.split_once(':').is_some_and(|(e, s)| {
                        !e.is_empty()
                            && e.bytes()
                                .all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_')
                            && s.parse::<u64>().is_ok()
                    })
                {
                    return Err(IO);
                }
                let value: Value = serde_json::from_str(&data.join("\n")).map_err(|_| IO)?;
                emit(json!({"kind":kind,"data":value}))?;
                id.clone_into(last);
            } else if kind == "reconnect" {
                return Err(IO);
            }
            self.bytes.clear();
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::fs::{PermissionsExt, symlink};

    #[test]
    fn exact_origin_allowlist() {
        for url in [
            DEFAULT,
            "https://node.tail-9.ts.net:443/",
            "http://127.0.0.1:8765",
        ] {
            assert!(validate_server(url).is_ok(), "{url}");
        }
        for url in [
            "https://ts.net:8447",
            "https://evilts.net:443",
            "https://a.ts.net.evil:8447",
            "https://a.ts.net:443/..",
            "http://a.ts.net:8447",
            "http://127.1:80",
            "http://localhost:8000",
            "https://127.0.0.1:8447",
            "http://127.0.0.1:0",
            "http://127.0.0.1:9000?token=oops",
            concat!("https://", "user@", "a.ts.net:443"),
            "https://x.ts.net:443#test",
            "https://a..ts.net:80",
            "ftp://x.ts.net:80",
            "http://[::1]:9900",
            "https://-name.ts.net:443",
            "https://a.ts.net:443\\evil",
        ] {
            assert!(validate_server(url).is_err(), "{url}");
        }
        for id in [
            "x",
            "../outside",
            "valid%2fescape",
            "UPPERcase",
            "aaaaaaaa?key",
            &"x".repeat(65),
        ] {
            assert!(validate_id(id).is_err())
        }
        assert!(validate_id("a9_-b234").is_ok());
    }

    #[test]
    fn credential_mode_and_symlink() {
        let d = tempfile::tempdir().unwrap();
        let f = d.path().join("token");
        std::fs::write(&f, "temporary\n").unwrap();
        std::fs::set_permissions(&f, std::fs::Permissions::from_mode(0o640)).unwrap();
        assert!(private_setting(&f).is_err());
        std::fs::set_permissions(&f, std::fs::Permissions::from_mode(0o600)).unwrap();
        assert_eq!(private_setting(&f).unwrap().unwrap(), "temporary");
        let link = d.path().join("link");
        symlink(f, &link).unwrap();
        assert!(private_setting(&link).is_err());
    }

    #[test]
    fn optional_owner_origin_is_validated() {
        let d = tempfile::tempdir().unwrap();
        let f = d.path().join("observer.url");
        assert_eq!(Remote::with_config(d.path()).unwrap().base, DEFAULT);
        std::fs::write(&f, "https://not-allowed.invalid:1234").unwrap();
        std::fs::set_permissions(&f, std::fs::Permissions::from_mode(0o600)).unwrap();
        assert!(Remote::with_config(d.path()).is_err());
        std::fs::write(&f, "http://127.0.0.1:1234/\n").unwrap();
        assert_eq!(
            Remote::with_config(d.path()).unwrap().base,
            "http://127.0.0.1:1234"
        );
        std::fs::set_permissions(&f, std::fs::Permissions::from_mode(0o644)).unwrap();
        assert!(Remote::with_config(d.path()).is_err());
    }

    #[test]
    fn https_never_falls_back_from_an_insecure_token() {
        let dir = tempfile::tempdir().unwrap();
        let remote = Remote::with_config(dir.path()).unwrap();
        assert!(remote.base.starts_with("https://"));
        assert!(remote.get("/api/snapshot").is_ok());
        let file = dir.path().join("observer.token");
        std::fs::write(&file, "synthetic\n").unwrap();
        std::fs::set_permissions(&file, std::fs::Permissions::from_mode(0o644)).unwrap();
        assert_eq!(remote.get("/api/snapshot").unwrap_err(), AUTH);
    }

    #[test]
    fn invalid_stream_records_preserve_cursor() {
        let mut last = "epoch:6".to_owned();
        for record in [
            "event: reconnect\ndata: {}\n\n",
            "id: missing\nevent: update\ndata: {}\n\n",
            "id: :7\nevent: update\ndata: {}\n\n",
            "id: bad epoch:7\nevent: update\ndata: {}\n\n",
            "id: epoch:18446744073709551616\nevent: update\ndata: {}\n\n",
        ] {
            assert_eq!(
                Decoder::default().push(record.as_bytes(), &mut last, |_| panic!(
                    "emitted invalid event"
                )),
                Err(IO)
            );
            assert_eq!(last, "epoch:6");
        }
        let mut decoder = Decoder {
            bytes: vec![b'x'; 8 << 20],
        };
        assert_eq!(decoder.push(b"x", &mut last, |_| panic!()), Err(IO));
        assert_eq!(last, "epoch:6");
    }

    #[test]
    fn split_stream_and_resume() {
        let mut decoder = Decoder::default();
        let mut last = String::new();
        let sent = std::cell::RefCell::new(Vec::new());
        let record = "retry: 1500\r\n\r\n: keepalive\n\nid: epoch:5\r\nevent: resnapshot\r\ndata: {\"node\":\"α\"}\r\n\r\nid: epoch:6\nevent: update\ndata: {}\n\n";
        for byte in record.as_bytes().chunks(1) {
            decoder
                .push(byte, &mut last, |event| {
                    sent.borrow_mut().push(event);
                    Ok(())
                })
                .unwrap();
        }
        assert_eq!(sent.borrow().len(), 2);
        assert_eq!(sent.borrow()[0]["data"]["node"], "α");
        assert_eq!(last, "epoch:6");
        assert!(
            decoder
                .push(
                    b"id: epoch:7\nevent: update\ndata: invalid\n\n",
                    &mut last,
                    |_| Ok(())
                )
                .is_err()
        );
        assert_eq!(last, "epoch:6");
    }
}

#[cfg(test)]
mod transport_tests {
    use super::*;
    use axum::{Router, body::Body, extract::Request, http::Response};
    use std::os::unix::fs::PermissionsExt;

    #[tokio::test]
    async fn loopback_tls_requires_trust_and_matching_hostname() {
        use std::io::{BufRead, BufReader};
        use std::process::{Command, Stdio};
        let dir = tempfile::tempdir().unwrap();
        let mut server = Command::new("node")
            .arg(Path::new(env!("CARGO_MANIFEST_DIR")).join("../audit/tls.mjs"))
            .current_dir(dir.path())
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .spawn()
            .unwrap();
        let mut port = String::new();
        BufReader::new(server.stdout.take().unwrap())
            .read_line(&mut port)
            .unwrap();
        let mut remote = Remote::with_config(dir.path()).unwrap();
        remote
            .probe_tls(port.trim().parse().unwrap(), &dir.path().join("ca.pem"))
            .await;
        // wait closes stdin, signalling the fixture to shut down.
        assert!(server.wait().unwrap().success());
    }

    #[tokio::test]
    async fn authenticate_and_verify_again_in_rust() {
        let addr = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let dir = tempfile::tempdir().unwrap();
        let mut remote = Remote::with_config(dir.path()).unwrap();
        remote.base = validate_server(&format!("http://{}", addr.local_addr().unwrap())).unwrap();
        remote.credential = dir.path().join("token");
        let router = Router::new().fallback(|req: Request| async move {
            if req.headers().get("authorization").and_then(|x|x.to_str().ok())!=Some("Bearer synthetic") || req.uri().query().is_some() {
                return Response::builder().status(403).body(Body::empty()).unwrap()
            }
            let payload=match req.uri().path() {
                "/redirect" => return Response::builder().status(302).header("Location","/api/archives/correct1/manifest").body(Body::empty()).unwrap(),
                "/api/archives/correct1/manifest"|"/api/archives/forged01/manifest"=>json!({"opaque_id":"correct1","sha256":crate::hex(&Sha256::digest(b"ok"))}).to_string(),
                "/api/archives/modified/manifest"=>json!({"opaque_id":"modified","sha256":crate::hex(&Sha256::digest(b"expected"))}).to_string(),
                "/explorers/correct1/index.html"|"/explorers/forged01/index.html"|"/explorers/modified/index.html"=>"ok".to_string(),
                _=>return Response::builder().status(404).body(Body::empty()).unwrap(),
            };
            Response::new(Body::from(payload))
        });
        let task = tokio::spawn(async move { axum::serve(addr, router).await.unwrap() });
        assert!(remote.verified_html("correct1").await.is_err());
        std::fs::write(&remote.credential, "synthetic\n").unwrap();
        std::fs::set_permissions(&remote.credential, std::fs::Permissions::from_mode(0o600))
            .unwrap();
        assert!(remote.json("/redirect").await.is_err());
        assert_eq!(remote.verified_html("correct1").await.unwrap(), b"ok");
        assert_eq!(
            remote.verified_html("modified").await.unwrap_err(),
            INTEGRITY
        );
        assert_eq!(
            remote.verified_html("forged01").await.unwrap_err(),
            INTEGRITY
        );
        task.abort();
    }
}
