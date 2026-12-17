export const configs = {
    orgs: {
        title: 'Организация',
        newTitle: 'Новая организация',
        fields: {
            code: 'Код',
            name: 'Название',
            disp_name: 'Отображаемое название'
        }
    },
    subdivisions: {
        title: 'Подразделение',
        newTitle: 'Новое подразделение',
        fields: {
            code: 'Код',
            name: 'Название',
            status: 'Статус',
            is_disbanded: 'Расформировано',
            formed_date: 'Дата формирования',
            disbanded_date: 'Дата расформирования'
        }
    },
    positions: {
        title: 'Должность',
        newTitle: 'Новая должность',
        fields: {
            code: 'Код',
            name: 'Название',
            status: 'Статус',
            is_boss: 'Руководящая',
            start_date: 'Начало существования',
            finish_date: 'Конец существования'
        }
    }
}
