export const configs = {
    orgs: {
        title: 'Организация',
        fields: {
            code: 'Код',
            name: 'Название',
            disp_name: 'Отображаемое название'
        }
    },
    subdivisions: {
        title: 'Подразделение',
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
        title: 'Штатная единица',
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
