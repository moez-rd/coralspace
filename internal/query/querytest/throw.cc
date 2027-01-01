//go:build cgo && duckdb_arrow

#include <stdexcept>
#include <thread>

extern "C" void coralspace_throw_on_thread(void) {
	std::thread([] { throw std::runtime_error("escaped"); }).detach();
}
