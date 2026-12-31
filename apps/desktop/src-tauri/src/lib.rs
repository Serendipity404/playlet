mod credentials;
mod native;

use serde_json::{json, Map, Value};
use tauri::{AppHandle, Manager, WebviewUrl, WebviewWindowBuilder, WindowEvent};

fn dispatch_core(app: &AppHandle, request: Map<String, Value>) -> Result<Value, String> {
    let family_id = app.config().identifier == "app.playlet.desktop.family";
    if family_id != cfg!(feature = "family") {
        return Err("应用标识与构建渠道不匹配".into());
    }
    let app_data = app.path().app_data_dir().map_err(|e| e.to_string())?;
    let resources = app.path().resource_dir().map_err(|e| e.to_string())?;
    credentials::dispatch(request, &app_data, &resources, &app.config().identifier)
}

#[tauri::command]
async fn core_request(app: AppHandle, request: Map<String, Value>) -> Result<Value, String> {
    if matches!(
        request.get("action").and_then(Value::as_str),
        Some("sourceVerificationProxyOpen" | "sourceVerificationProxyClose")
    ) {
        return Err("此操作只能由桌面验证窗口调用".into());
    }
    tauri::async_runtime::spawn_blocking(move || dispatch_core(&app, request))
        .await
        .map_err(|e| e.to_string())?
}

fn official_page(url: &str) -> bool {
    let Some(path) = url.strip_prefix("https://hongguoduanju.com/player/") else {
        return false;
    };
    let Some((series, video)) = path.split_once('/') else {
        return false;
    };
    (1..=20).contains(&series.len())
        && series.bytes().all(|b| b.is_ascii_digit())
        && (1..=128).contains(&video.len())
        && video
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b == b'_' || b == b'-')
}

#[tauri::command]
async fn open_hongguo(url: String) -> Result<(), String> {
    if !official_page(&url) {
        return Err("官网地址无效".into());
    }
    open_in_browser(url)
}

fn project_page(url: &str) -> bool {
    let Some(path) = url.strip_prefix("https://github.com/Serendipity404/playlet") else {
        return false;
    };
    if matches!(path, "" | "/issues") {
        return true;
    }
    let version = |tag: &str| {
        let numeric = tag.strip_prefix('v').unwrap_or(tag);
        let fields: Vec<_> = numeric.split('.').collect();
        fields.len() == 3
            && fields
                .iter()
                .all(|field| !field.is_empty() && field.bytes().all(|byte| byte.is_ascii_digit()))
    };
    if let Some(tag) = path.strip_prefix("/releases/tag/") {
        return version(tag);
    }
    if let Some((tag, name)) = path
        .strip_prefix("/releases/download/")
        .and_then(|s| s.split_once('/'))
    {
        return version(tag)
            && ["", "family-"].iter().any(|channel| {
                ["linux-amd64.deb", "windows-x64-setup.exe"]
                    .iter()
                    .any(|suffix| {
                        name == format!("Playlet-{}-{channel}{suffix}", tag.trim_start_matches('v'))
                    })
            });
    }
    false
}

#[tauri::command]
async fn open_project_page(url: String) -> Result<(), String> {
    if !project_page(&url) {
        return Err("项目链接无效".into());
    }
    open_in_browser(url)
}

fn open_in_browser(url: String) -> Result<(), String> {
    #[cfg(target_os = "linux")]
    let mut command = std::process::Command::new("xdg-open");
    #[cfg(target_os = "windows")]
    let mut command = std::process::Command::new("explorer.exe");
    command
        .arg(url)
        .spawn()
        .map(|mut child| {
            std::thread::spawn(move || {
                let _ = child.wait();
            });
        })
        .map_err(|_| "无法打开系统浏览器".into())
}

#[test]
fn restrict_official_links() {
    assert!(official_page("https://hongguoduanju.com/player/123/a1-x_2"));
    assert!(!official_page(
        "https://hongguoduanju.com/player/123/../../"
    ));
    assert!(!official_page(
        "https://hongguoduanju.com@other.org/player/123/vid"
    ));
}

#[test]
fn restrict_project_links() {
    let base = "https://github.com/Serendipity404/playlet";
    assert!(project_page(&format!("{base}/issues")));
    assert!(project_page(&format!("{base}/releases/tag/v1.0.6")));
    assert!(project_page(&format!(
        "{base}/releases/download/v1.0.6/Playlet-1.0.6-family-windows-x64-setup.exe"
    )));
    assert!(!project_page(&format!("{base}.other.org")));
    assert!(!project_page(&format!(
        "{base}/releases/tag/v1.0.6/../../.."
    )));
    assert!(!project_page(&format!(
        "{base}/releases/download/v1.0.6/unexpected.exe"
    )));
}

const SUPJAV_VERIFY_URL: &str = "https://supjav.com/zh/";
const VERIFY_USER_AGENT: &str = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36";

fn close_verify_window(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("source_verify") {
        let _ = window.close();
    }
}

fn close_verify_proxy(app: &AppHandle, session: &str, port: u16) {
    let _ = dispatch_core(
        app,
        Map::from_iter([
            ("action".into(), json!("sourceVerificationProxyClose")),
            ("session".into(), json!(session)),
            ("port".into(), json!(port)),
        ]),
    );
}

#[tauri::command]
async fn source_verify_open(app: AppHandle, session: String) -> Result<(), String> {
    if let Some(window) = app.get_webview_window("source_verify") {
        return window
            .set_focus()
            .map_err(|_| "无法聚焦官网验证窗口".into());
    }
    let url = SUPJAV_VERIFY_URL.parse().map_err(|_| "官网验证地址无效")?;
    let profile = tempfile::Builder::new()
        .prefix("playlet-verify-")
        .tempdir()
        .map_err(|_| "无法创建独立的验证窗口配置")?;
    let request = Map::from_iter([
        ("action".into(), json!("sourceVerificationProxyOpen")),
        ("session".into(), json!(&session)),
    ]);
    let host = app.clone();
    let reply = tauri::async_runtime::spawn_blocking(move || dispatch_core(&host, request))
        .await
        .map_err(|_| "无法启动官网验证代理")??;
    if reply["ok"] != true {
        return Err(reply["error"]
            .as_str()
            .unwrap_or("无法启动官网验证代理")
            .into());
    }
    let port = reply["data"]["port"]
        .as_u64()
        .and_then(|value| u16::try_from(value).ok())
        .filter(|value| *value != 0)
        .ok_or("官网验证代理端口无效")?;
    let proxy = format!("http://127.0.0.1:{port}")
        .parse()
        .map_err(|_| "官网验证代理地址无效")?;
    let window = match WebviewWindowBuilder::new(&app, "source_verify", WebviewUrl::External(url))
        .title("SupJav 官网验证")
        .inner_size(1024.0, 760.0)
        .user_agent(VERIFY_USER_AGENT)
        .data_directory(profile.path().to_path_buf())
        .proxy_url(proxy)
        .build()
    {
        Ok(window) => window,
        Err(_) => {
            close_verify_proxy(&app, &session, port);
            return Err("无法打开官网验证窗口".into());
        }
    };
    window.on_window_event(move |event| {
        // Keep the WebView2 user data directory until the verification window closes.
        let _profile = &profile;
        if matches!(event, WindowEvent::Destroyed) {
            close_verify_proxy(&app, &session, port);
        }
    });
    Ok(())
}

fn supjav_cookie(cookies: Vec<tauri::webview::Cookie<'static>>) -> String {
    let mut values = std::collections::BTreeMap::new();
    for cookie in cookies {
        let Some(domain) = cookie.domain() else {
            continue;
        };
        let host = domain.trim_start_matches('.');
        if host != "supjav.com" && host != "www.supjav.com" {
            continue;
        }
        let name = cookie.name();
        if !name.is_empty() {
            values.insert(name.to_string(), format!("{}={}", name, cookie.value()));
        }
    }
    values.into_values().collect::<Vec<_>>().join("; ")
}

#[tauri::command]
async fn source_verify_capture(app: AppHandle) -> Result<Value, String> {
    let window = app
        .get_webview_window("source_verify")
        .ok_or_else(|| "请先打开 SupJav 官网验证窗口".to_string())?;
    let cookies = window
        .cookies()
        .map_err(|_| "无法读取验证 Cookie".to_string())?;
    let cookie = supjav_cookie(cookies);
    if cookie.is_empty() {
        return Err("尚未取得验证 Cookie，请在官网页面完成人机验证后重试".into());
    }
    let mut session = Map::new();
    session.insert("cookie".into(), Value::String(cookie));
    session.insert("userAgent".into(), Value::String(VERIFY_USER_AGENT.into()));
    session.insert("url".into(), Value::String(SUPJAV_VERIFY_URL.into()));
    Ok(Value::Object(session))
}

#[tauri::command]
async fn source_verify_close(app: AppHandle) -> Result<(), String> {
    close_verify_window(&app);
    Ok(())
}

#[test]
fn verify_url_is_official_https() {
    let url: tauri::Url = SUPJAV_VERIFY_URL.parse().unwrap();
    assert_eq!(url.scheme(), "https");
    assert_eq!(url.host_str(), Some("supjav.com"));
    assert_eq!(url.path(), "/zh/");
}

pub fn run() {
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![
            core_request,
            open_hongguo,
            open_project_page,
            source_verify_open,
            source_verify_capture,
            source_verify_close
        ])
        .run(tauri::generate_context!())
        .expect("failed to run Playlet");
}
