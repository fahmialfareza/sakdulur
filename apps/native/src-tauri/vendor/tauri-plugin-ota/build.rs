const COMMANDS: &[&str] = &["ready", "current"];

fn main() {
    tauri_plugin::Builder::new(COMMANDS).build();
}
