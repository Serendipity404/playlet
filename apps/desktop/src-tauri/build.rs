fn main() {
    let manifest = tauri_build::AppManifest::new().commands(&["core_request", "open_hongguo"]);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(manifest))
        .expect("failed to configure Playlet desktop");
}
