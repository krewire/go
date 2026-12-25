module pkg.krewire.com/go/storage

go 1.27.3

require (
	github.com/chai2010/webp v1.4.0
	github.com/disintegration/imaging v1.6.2
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/data v0.1.0
	pkg.krewire.com/go/file v0.1.0
	pkg.krewire.com/go/testing v0.1.0
)

replace (
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/data => ../data
	pkg.krewire.com/go/file => ../file
	pkg.krewire.com/go/testing => ../testing
)
