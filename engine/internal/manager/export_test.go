package manager

// SetRemoveFileForTest troca a função que apaga cada arquivo e devolve a
// função que desfaz a troca.
func SetRemoveFileForTest(fn func(string) error) (restore func()) {
	prev := removeFile
	removeFile = fn
	return func() { removeFile = prev }
}
