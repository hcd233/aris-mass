package atomicfile

const (
	hiddenPrefix     = "."
	temporaryPattern = ".tmp-*"
)

const (
	createTempEN    = "create temporary file"
	createTempZH    = "无法创建临时文件"
	secureTempEN    = "secure temporary file"
	secureTempZH    = "无法设置临时文件权限"
	writeTempEN     = "write temporary file"
	writeTempZH     = "写入临时文件失败"
	syncTempEN      = "sync temporary file"
	syncTempZH      = "同步临时文件失败"
	closeTempEN     = "close temporary file"
	closeTempZH     = "关闭临时文件失败"
	replaceTargetEN = "replace file"
	replaceTargetZH = "替换文件失败"
)
