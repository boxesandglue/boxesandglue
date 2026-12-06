_APPLICATION_NAME := galley
_APPLICATION_DESCRIPTION := A TeX-style PDF typesetting library for Go.
_APPLICATION_COPYRIGHT := 2026 © Andrea Funtò
_APPLICATION_LICENSE := BSD-3-Clause
_APPLICATION_LICENSE_URL := https://opensource.org/license/bsd-3-clause
_APPLICATION_MAINTAINER=dihedron.dev@gmail.com
_APPLICATION_VENDOR=dihedron.dev@gmail.com
_APPLICATION_PRODUCER_URL=https://github.com/dihedron/
_APPLICATION_DOWNLOAD_URL=$(_APPLICATION_PRODUCER_URL)$(_APPLICATION_NAME)

include help.mk
include go.mk
include release.mk
-include custom.mk
