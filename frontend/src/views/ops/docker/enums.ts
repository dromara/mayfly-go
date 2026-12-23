import { EnumValue } from '@/common/Enum';

export const ContainerStateEnum = {
    Running: EnumValue.of('running', 'docker.running').tagTypeSuccess().setExtra({ icon: 'VideoPlay' }),
    Stop: EnumValue.of('exited', 'docker.stopped').tagTypeDanger().setExtra({ icon: 'VideoPause' }),
};

export const ImageStateEnum = {
    Used: EnumValue.of(1, 'docker.used').tagTypeSuccess(),
    UnUsed: EnumValue.of(0, 'docker.unUsed').tagTypeInfo(),
};
