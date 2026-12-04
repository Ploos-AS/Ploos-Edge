package lifecycle

// Store uses a dedicated filename under an existing operator-controlled
// directory. On Linux a stable directory descriptor also serves as the lock.
type Store struct{ Directory string }
