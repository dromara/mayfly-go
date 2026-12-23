package application

// 公共列属性 key（由属性集组合，值写入 t_resource 物理列）
const (
	AttrHost                 = "host"
	AttrPort                 = "port"
	AttrVariant              = "variant"
	AttrSshTunnelMachineCode = "sshTunnelMachineCode"
)

// 公共属性集：组合而非继承
const (
	AttrSetHost     = "AttrSetHost"
	AttrSetHostPort = "AttrSetHostPort"
	AttrSetVariant  = "AttrSetVariant"
	AttrSetTunnel   = "AttrSetTunnel"
)

var attrSetKeys = map[string][]string{
	AttrSetHost:     {AttrHost},
	AttrSetHostPort: {AttrHost, AttrPort},
	AttrSetVariant:  {AttrVariant},
	AttrSetTunnel:   {AttrSshTunnelMachineCode},
}
