// laravel::db::migrations! reads database/migrations when the crate compiles; without this, a migration added to the
// folder would not be built in until another source file changed.
fn main() {
    println!("cargo:rerun-if-changed=database/migrations");
}
