package gui

// Dropped files reach the Windows window as paths, so nothing is kept in
// the temporary folder there (the browser front end is not used).

func lockDropDir(string) func() { return func() {} }

func removeStaleDrops() {}
