//go:build cgo && duckdb_arrow

#include <cstring>
#include <cxxabi.h>
#include <exception>
#include <typeinfo>
#include <unistd.h>

static void say(const char *text) {
	ssize_t written = write(STDERR_FILENO, text, strlen(text));
	(void)written;
}

// Runs where the exception escaped, so it takes no lock and no memory.
static void end_process() {
	std::type_info *type = abi::__cxa_current_exception_type();
	say("query ends: a C++ exception escaped: ");
	say(type ? type->name() : "of no known type");
	say("\n");
	_exit(134);
}

extern "C" void coralspace_exit_on_escaped_exception(void) { std::set_terminate(end_process); }
