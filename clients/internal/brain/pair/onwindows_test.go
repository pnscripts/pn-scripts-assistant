package pair

import "runtime"

// onWindows: file modes there do not say who may read a file.
const onWindows = runtime.GOOS == "windows"
