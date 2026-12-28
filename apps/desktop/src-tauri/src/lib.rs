mod native;

use serde_json::{Map, Value};
use tauri::{AppHandle, Manager};

#[tauri::command]
async fn core_request(app: AppHandle, request: Map<String, Value>) -> Result<Value, String> {
    tauri::async_runtime::spawn_blocking(move || {
        let family_id = app.config().identifier == "app.playlet.desktop.family";
        if family_id != cfg!(feature = "family") {
            return Err("应用标识与构建渠道不匹配".into());
        }
        let app_data = app.path().app_data_dir().map_err(|e| e.to_string())?;
        let resources = app.path().resource_dir().map_err(|e| e.to_string())?;
        native::dispatch(request, &app_data, &resources)
    })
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

pub fn run() {
    tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![core_request, open_hongguo])
        .run(tauri::generate_context!())
        .expect("failed to run Playlet");
}
